package component

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/Masterminds/semver/v3"

	"github.com/hearthroom/cli/internal/gamecontract"
)

const memberSources = "/me/component-sources"

type AccountSource struct {
	Owner   string          `json:"owner"`
	Repo    string          `json:"repo"`
	Name    string          `json:"name"`
	Title   json.RawMessage `json:"title,omitempty"`
	Blocked bool            `json:"blocked,omitempty"`
}

func (s AccountSource) repository() (string, error) {
	if strings.Contains(s.Repo, "/") {
		return Repository(s.Repo, "")
	}
	return Repository(s.Owner+"/"+s.Repo, "")
}

type AccountSources struct {
	Items []AccountSource `json:"items"`
	Max   int             `json:"max"`
}

func (c Catalog) Sources(ctx context.Context) (AccountSources, error) {
	var result AccountSources
	err := c.Site.SiteDo(ctx, http.MethodGet, memberSources, nil, &result)
	return result, err
}

func (c Catalog) AddSource(ctx context.Context, input string) (AccountSource, error) {
	repo, err := Repository(input, c.Site.Site)
	if err != nil {
		return AccountSource{}, err
	}
	var response struct {
		Item AccountSource `json:"item"`
	}
	err = c.Site.SiteDo(ctx, http.MethodPost, memberSources, map[string]string{"repo": "github:" + repo}, &response)
	return response.Item, err
}

func (c Catalog) RemoveSource(ctx context.Context, input string) error {
	repo, err := Repository(input, c.Site.Site)
	if err != nil {
		return err
	}
	return c.Site.SiteDo(ctx, http.MethodDelete, memberSources+"/"+repo, nil, nil)
}

func (c Catalog) findSource(ctx context.Context, namespace string) (AccountSource, string, error) {
	sources, err := c.Sources(ctx)
	if err != nil {
		return AccountSource{}, "", err
	}
	for _, s := range sources.Items {
		if s.Name == namespace {
			if s.Blocked {
				return s, "", fmt.Errorf("component source %s is blocked", namespace)
			}
			repo, err := s.repository()
			return s, repo, err
		}
	}
	return AccountSource{}, "", fmt.Errorf("component source %s was not added to this account", namespace)
}

type personalComponent struct {
	ID       string          `json:"id"`
	Version  string          `json:"version"`
	Dir      string          `json:"dir"`
	Commit   string          `json:"commit"`
	Rating   string          `json:"rating"`
	License  string          `json:"license"`
	Manifest json.RawMessage `json:"manifest"`
	Added    bool            `json:"added"`
}

func (c Catalog) ShowPersonal(ctx context.Context, id string) (CatalogEntry, error) {
	namespace, name, _ := strings.Cut(id, "/")
	_, repo, err := c.findSource(ctx, namespace)
	if err != nil {
		return CatalogEntry{}, err
	}
	var detail personalComponent
	err = c.Site.SiteDo(ctx, http.MethodGet, memberSources+"/"+repo+"/components/"+name, nil, &detail)
	if err != nil {
		return CatalogEntry{}, err
	}
	if detail.ID != id || !detail.Added || !commitPattern.MatchString(detail.Commit) {
		return CatalogEntry{}, errors.New("the account source did not confirm this component")
	}
	return CatalogEntry{ID: id, Source: "github:" + repo, Version: detail.Version, Directory: detail.Dir,
		Commit: detail.Commit, Rating: detail.Rating, License: detail.License, Manifest: detail.Manifest}, nil
}

// LookupPersonal pins the source tag before requesting authorization for that
// exact commit. The server must confirm the commit and membership.
func (c Catalog) LookupPersonal(ctx context.Context, id, exact string, constraints *semver.Constraints, previous *Locked) (CatalogEntry, error) {
	namespace, name, _ := strings.Cut(id, "/")
	_, repo, err := c.findSource(ctx, namespace)
	if err != nil {
		return CatalogEntry{}, err
	}
	if previous != nil && !strings.EqualFold(previous.Source, "github:"+repo) {
		return CatalogEntry{}, fmt.Errorf("%s now points to github:%s; the lock records %s", id, repo, previous.Source)
	}
	version, commit, err := c.GitHub.ComponentTag(ctx, repo, name, exact, constraints)
	if err != nil {
		return CatalogEntry{}, err
	}
	q := url.Values{"version": {version}, "commit": {commit}, "install": {"1"}}
	var proof personalComponent
	err = c.Site.SiteDo(ctx, http.MethodGet, memberSources+"/"+repo+"/components/"+name+"?"+q.Encode(), nil, &proof)
	if err != nil {
		return CatalogEntry{}, err
	}
	if proof.ID != id || proof.Version != version || !proof.Added || proof.Commit != commit || !gamecontract.RelativePath(proof.Dir) {
		return CatalogEntry{}, fmt.Errorf("the account source did not authorize installation of %s@%s at commit %s", id, version, commit)
	}
	data, err := c.GitHub.File(ctx, repo, commit, SourceFile, IndexLimit)
	if err != nil {
		return CatalogEntry{}, err
	}
	if err := gamecontract.Validate("hearthroom-source", data); err != nil {
		return CatalogEntry{}, err
	}
	var source Source
	if err := json.Unmarshal(data, &source); err != nil {
		return CatalogEntry{}, err
	}
	if source.Name != namespace || !slices.Contains(source.Components, proof.Dir) {
		return CatalogEntry{}, fmt.Errorf("%s@%s is not declared by the tagged source", id, version)
	}
	raw, err := c.GitHub.File(ctx, repo, commit, proof.Dir+"/"+ComponentFile, IndexLimit)
	if err != nil {
		return CatalogEntry{}, err
	}
	if !sameObject(raw, proof.Manifest) {
		return CatalogEntry{}, fmt.Errorf("%s@%s: tagged component differs from the authorized manifest", id, version)
	}
	var manifest Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return CatalogEntry{}, err
	}
	license := manifest.License
	if license == "" {
		license = source.License
	}
	if err := checkLicense("", license); err != nil {
		return CatalogEntry{}, err
	}
	if manifest.Rating != proof.Rating || license != proof.License {
		return CatalogEntry{}, fmt.Errorf("%s@%s: tagged rating or license differs from the authorized component", id, version)
	}
	return CatalogEntry{ID: id, Source: "github:" + repo, Version: version, Directory: proof.Dir,
		Commit: commit, Rating: proof.Rating, License: proof.License, ManifestSHA256: digest(raw), Manifest: raw}, nil
}

func (c Catalog) personalPage(ctx context.Context, source AccountSource, query url.Values) (CatalogPage, error) {
	var page CatalogPage
	if source.Blocked {
		return page, fmt.Errorf("component source %s is blocked", source.Name)
	}
	repo, err := source.repository()
	if err != nil {
		return page, err
	}
	params := url.Values{}
	for _, name := range []string{"kind", "engine", "q", "limit", "offset"} {
		if value := query.Get(name); value != "" {
			params.Set(name, value)
		}
	}
	path := memberSources + "/" + repo + "/components?" + params.Encode()
	var result struct {
		Items []struct {
			personalComponent
			Title   json.RawMessage `json:"title"`
			Summary json.RawMessage `json:"summary"`
		} `json:"items"`
		Limit   int  `json:"limit"`
		Offset  int  `json:"offset"`
		HasNext bool `json:"hasNext"`
	}
	if err := c.Site.SiteDo(ctx, http.MethodGet, path, nil, &result); err != nil {
		return page, err
	}
	page = CatalogPage{Items: []CatalogEntry{}, Limit: result.Limit, Offset: result.Offset, HasNext: result.HasNext}
	for _, item := range result.Items {
		if !strings.HasPrefix(item.ID, source.Name+"/") {
			return page, fmt.Errorf("unexpected component %s in source %s", item.ID, source.Name)
		}
		title, summary := localizedCatalogText(item.Title), localizedCatalogText(item.Summary)
		search := strings.ToLower(query.Get("q"))
		if search != "" && !strings.Contains(strings.ToLower(item.ID+" "+title+" "+summary), search) {
			continue
		}
		page.Items = append(page.Items, CatalogEntry{ID: item.ID, Version: item.Version, Source: "github:" + repo, Directory: item.Dir,
			Commit: item.Commit, Rating: item.Rating, License: item.License, Title: title, Summary: summary})
	}
	return page, nil
}

func localizedCatalogText(value json.RawMessage) string {
	var text string
	if json.Unmarshal(value, &text) == nil {
		return text
	}
	var labels map[string]string
	_ = json.Unmarshal(value, &labels)
	return labels["en"]
}
