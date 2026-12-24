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
	Owner  string          `json:"owner"`
	Repo   string          `json:"repo"`
	Name   string          `json:"name"`
	Title  json.RawMessage `json:"title,omitempty"`
	Status string          `json:"status,omitempty"`
	// BlockedCommits is nil when the site did not say, which is not the same as none.
	BlockedCommits []string `json:"blockedCommits"`
}

// Blocked is about the whole source; single commits are in BlockedCommits.
func (s AccountSource) Blocked() bool { return s.Status == "blocked" }

func (s AccountSource) repository() (string, error) {
	if strings.Contains(s.Repo, "/") {
		return Repository(s.Repo, "")
	}
	return Repository(s.Owner+"/"+s.Repo, "")
}

type AccountSources struct {
	Items []AccountSource `json:"items"`
	Max   int             `json:"max"`
	// AllowAdult is the account's own setting for adult content.
	AllowAdult bool `json:"allowAdult"`
}

func (c Catalog) Sources(ctx context.Context) (AccountSources, error) {
	var result AccountSources
	err := c.siteDo(ctx, http.MethodGet, memberSources, nil, &result)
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
	err = c.siteDo(ctx, http.MethodPost, memberSources, map[string]string{"repo": "github:" + repo}, &response)
	return response.Item, err
}

func (c Catalog) RemoveSource(ctx context.Context, input string) error {
	repo, err := Repository(input, c.Site.Site)
	if err != nil {
		return err
	}
	return c.siteDo(ctx, http.MethodDelete, memberSources+"/"+repo, nil, nil)
}

func (c Catalog) findSource(ctx context.Context, namespace string) (AccountSource, string, error) {
	source, _, err := c.accountSource(ctx, namespace)
	if err != nil {
		return source, "", err
	}
	repo, err := source.repository()
	return source, repo, err
}

func (c Catalog) accountSource(ctx context.Context, namespace string) (AccountSource, AccountSources, error) {
	sources, err := c.Sources(ctx)
	if err != nil {
		return AccountSource{}, sources, err
	}
	for _, s := range sources.Items {
		if s.Name == namespace {
			if s.Blocked() {
				return s, sources, fmt.Errorf("component source %s is blocked", namespace)
			}
			return s, sources, nil
		}
	}
	return AccountSource{}, sources, fmt.Errorf("component source %s was not added to this account", namespace)
}

type personalComponent struct {
	Title      json.RawMessage `json:"title"`
	Summary    json.RawMessage `json:"summary"`
	Keywords   []string        `json:"keywords,omitempty"`
	Readme     *string         `json:"readme"`
	ReadmeLang *string         `json:"readmeLang"`
	ID         string          `json:"id"`
	Version    string          `json:"version"`
	Dir        string          `json:"dir"`
	Commit     string          `json:"commit"`
	Rating     string          `json:"rating"`
	License    string          `json:"license"`
	Manifest   json.RawMessage `json:"manifest"`
	Added      bool            `json:"added"`
}

func (c Catalog) ShowPersonal(ctx context.Context, id string) (CatalogDetail, error) {
	namespace, name, _ := strings.Cut(id, "/")
	_, repo, err := c.findSource(ctx, namespace)
	if err != nil {
		return CatalogDetail{}, err
	}
	var detail personalComponent
	path := memberSources + "/" + repo + "/components/" + name
	if query := c.detailQuery().Encode(); query != "" {
		path += "?" + query
	}
	err = c.siteDo(ctx, http.MethodGet, path, nil, &detail)
	if err != nil {
		return CatalogDetail{}, err
	}
	if detail.ID != id || !detail.Added || !commitPattern.MatchString(detail.Commit) {
		return CatalogDetail{}, errors.New("the account source did not confirm this component")
	}
	return detail.catalogDetail(repo), nil
}

func (d personalComponent) catalogDetail(repo string) CatalogDetail {
	return CatalogDetail{
		CatalogEntry: CatalogEntry{
			ID: d.ID, Source: "github:" + repo, Version: d.Version, Directory: d.Dir,
			Commit: d.Commit, Rating: d.Rating, License: d.License, Manifest: d.Manifest,
			Title: localizedCatalogText(d.Title), Summary: localizedCatalogText(d.Summary),
			Keywords: d.Keywords,
		},
		Readme: d.Readme, ReadmeLang: d.ReadmeLang,
	}
}

// LookupPersonal resolves a component of an added source for installation. The
// site only answers what its database knows: whether the account added the
// source, what is blocked, and whether the account sees adult content. Without
// that answer nothing is installed. The tag, commit, declaration, manifest,
// digests, license and rating are read from GitHub at the pinned commit.
func (c Catalog) LookupPersonal(ctx context.Context, id, exact string, constraints *semver.Constraints, previous *Locked) (CatalogDetail, error) {
	namespace, name, _ := strings.Cut(id, "/")
	account, sources, err := c.accountSource(ctx, namespace)
	if err != nil {
		return CatalogDetail{}, err
	}
	if account.Status != "ok" || account.BlockedCommits == nil {
		return CatalogDetail{}, fmt.Errorf("the site did not confirm that component source %s may be installed; try again later", namespace)
	}
	repo, err := account.repository()
	if err != nil {
		return CatalogDetail{}, err
	}
	if previous != nil && !strings.EqualFold(previous.Source, "github:"+repo) {
		return CatalogDetail{}, fmt.Errorf("%s now points to github:%s; the lock records %s", id, repo, previous.Source)
	}
	version, commit, err := c.GitHub.ComponentTag(ctx, repo, name, exact, constraints)
	if errors.Is(err, errGitHubMoved) {
		return CatalogDetail{}, fmt.Errorf("%s: %w; remove source github:%s and add it again at its new address", id, err, repo)
	}
	if err != nil {
		return CatalogDetail{}, err
	}
	if slices.ContainsFunc(account.BlockedCommits, func(blocked string) bool { return strings.EqualFold(blocked, commit) }) {
		return CatalogDetail{}, fmt.Errorf("%s@%s is blocked at commit %s", id, version, commit)
	}
	entry, raw, err := c.GitHub.taggedComponent(ctx, repo, commit, id, version)
	if err != nil {
		return CatalogDetail{}, err
	}
	if entry.Rating == "R" && !sources.AllowAdult {
		return CatalogDetail{}, fmt.Errorf("%s@%s is rated R; allow adult content in your account's settings on the site to install it", id, version)
	}
	return CatalogDetail{
		CatalogEntry: CatalogEntry{
			ID: id, Source: "github:" + repo, Version: version, Directory: entry.Dir, Commit: commit,
			Rating: entry.Rating, License: entry.License,
			ManifestSHA256: digest(raw), Manifest: raw,
			Title: c.localized(entry.Title), Summary: c.localized(entry.Summary), Keywords: entry.Keywords,
		},
	}, nil
}

// taggedComponent reads what a source declares at a commit: the component has to
// be listed by the source and its index, and its manifest has to agree with them.
func (g GitHub) taggedComponent(ctx context.Context, repo, commit, id, version string) (IndexEntry, []byte, error) {
	data, err := g.File(ctx, repo, commit, SourceFile, IndexLimit)
	if err != nil {
		return IndexEntry{}, nil, err
	}
	if err := gamecontract.Validate("hearthroom-source", data); err != nil {
		return IndexEntry{}, nil, err
	}
	var source Source
	if err := json.Unmarshal(data, &source); err != nil {
		return IndexEntry{}, nil, err
	}
	// The index is not held to the schema: another component of a kind this
	// build does not know must not block this one. The entry that is used is
	// compared with its manifest, which is.
	if data, err = g.File(ctx, repo, commit, IndexFile, IndexLimit); err != nil {
		return IndexEntry{}, nil, err
	}
	var index Index
	if err := json.Unmarshal(data, &index); err != nil {
		return IndexEntry{}, nil, fmt.Errorf("decode %s %s: %w", repo, IndexFile, err)
	}
	namespace, _, _ := strings.Cut(id, "/")
	named := func(entry IndexEntry) bool { return entry.ID == id }
	at := slices.IndexFunc(index.Components, named)
	if at >= 0 && slices.ContainsFunc(index.Components[at+1:], named) {
		return IndexEntry{}, nil, fmt.Errorf("%s is listed more than once in %s of github:%s", id, IndexFile, repo)
	}
	if source.Name != namespace || at < 0 || index.Components[at].Version != version || !slices.Contains(source.Components, index.Components[at].Dir) {
		return IndexEntry{}, nil, fmt.Errorf("%s@%s is not declared by the tagged source", id, version)
	}
	entry := index.Components[at]
	raw, err := g.File(ctx, repo, commit, entry.Dir+"/"+ComponentFile, IndexLimit)
	if err != nil {
		return entry, nil, err
	}
	if err := validateFetchedComponent(raw, id); err != nil {
		return entry, nil, fmt.Errorf("%s: %w", id, err)
	}
	var manifest Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return entry, nil, err
	}
	license := manifest.License
	if license == "" {
		license = source.License
	}
	if err := checkLicense("", license); err != nil {
		return entry, nil, err
	}
	if manifest.ID != id || manifest.Version != version || manifest.Kind != entry.Kind || manifest.Engine != entry.Engine ||
		manifest.Rating != entry.Rating || license != entry.License {
		return entry, nil, fmt.Errorf("%s@%s: the component manifest differs from the source index", id, version)
	}
	return entry, raw, nil
}

// ShowPersonalVersion is LookupPersonal with the README of that version.
func (c Catalog) ShowPersonalVersion(ctx context.Context, id, version string) (CatalogDetail, error) {
	detail, err := c.LookupPersonal(ctx, id, version, nil, nil)
	if err != nil {
		return detail, err
	}
	for _, file := range []struct{ name, lang string }{{"README." + c.language() + ".md", c.language()}, {"README.md", "default"}} {
		data, err := c.GitHub.File(ctx, detail.Source, detail.Commit, detail.Directory+"/"+file.name, 64<<10)
		if errors.Is(err, errGitHubNotFound) || errors.Is(err, errUnusableFile) {
			continue
		}
		if err != nil {
			return detail, err
		}
		text, lang := string(data), file.lang
		detail.Readme, detail.ReadmeLang = &text, &lang
		break
	}
	return detail, nil
}

// language is the language the site would answer in: Traditional Chinese unless
// asked, and English for one it does not have.
func (c Catalog) language() string {
	switch c.Lang {
	case "":
		return "zh-Hant"
	case "zh-Hant", "zh-Hans", "en", "ja", "ko":
		return c.Lang
	}
	return "en"
}

func (c Catalog) localized(labels map[string]string) string {
	if text := labels[c.language()]; text != "" {
		return text
	}
	return labels["en"]
}

func (c Catalog) personalPage(ctx context.Context, source AccountSource, query url.Values) (CatalogPage, error) {
	var page CatalogPage
	if source.Blocked() {
		return page, fmt.Errorf("component source %s is blocked", source.Name)
	}
	repo, err := source.repository()
	if err != nil {
		return page, err
	}
	params := url.Values{}
	for _, name := range []string{"kind", "engine", "q", "lang", "limit", "offset"} {
		if value := query.Get(name); value != "" {
			params.Set(name, value)
		}
	}
	path := memberSources + "/" + repo + "/components?" + params.Encode()
	var result struct {
		Items   []personalComponent `json:"items"`
		Limit   int                 `json:"limit"`
		Offset  int                 `json:"offset"`
		HasNext bool                `json:"hasNext"`
	}
	if err := c.siteDo(ctx, http.MethodGet, path, nil, &result); err != nil {
		return page, err
	}
	page = CatalogPage{Items: []CatalogEntry{}, Limit: result.Limit, Offset: result.Offset, HasNext: result.HasNext}
	for _, item := range result.Items {
		if !strings.HasPrefix(item.ID, source.Name+"/") {
			return page, fmt.Errorf("unexpected component %s in source %s", item.ID, source.Name)
		}
		title, summary := localizedCatalogText(item.Title), localizedCatalogText(item.Summary)
		entry := CatalogEntry{ID: item.ID, Version: item.Version, Source: "github:" + repo, Directory: item.Dir,
			Commit: item.Commit, Rating: item.Rating, License: item.License, Title: title, Summary: summary, Keywords: item.Keywords}
		if search := strings.TrimSpace(query.Get("q")); search != "" && ScoreEntry(search, entry, nil, 0) == 0 {
			continue
		}
		page.Items = append(page.Items, entry)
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
