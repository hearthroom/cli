package component

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/Masterminds/semver/v3"

	"github.com/hearthroom/cli/internal/api"
)

var componentID = regexp.MustCompile(`^[a-z0-9-]{2,32}/[a-z0-9-]{2,48}$`)

type CatalogEntry struct {
	ID             string          `json:"id"`
	Version        string          `json:"version"`
	Source         string          `json:"source"`
	Directory      string          `json:"directory"`
	Commit         string          `json:"commit"`
	ManifestSHA256 string          `json:"manifestSha256"`
	Rating         string          `json:"rating"`
	License        string          `json:"license"`
	Title          string          `json:"title"`
	Summary        string          `json:"summary"`
	Manifest       json.RawMessage `json:"manifest,omitempty"`
	Versions       []struct {
		Version string `json:"version"`
	} `json:"versions,omitempty"`
}

// CatalogDetail keeps the version-specific README out of search results.
type CatalogDetail struct {
	CatalogEntry
	Readme     *string `json:"readme"`
	ReadmeLang *string `json:"readmeLang"`
}

type CatalogPage struct {
	Items    []CatalogEntry `json:"items"`
	Limit    int            `json:"limit"`
	Offset   int            `json:"offset"`
	HasNext  bool           `json:"hasNext"`
	Warnings []string       `json:"warnings,omitempty"`
}

type Catalog struct {
	Site   *api.Client
	GitHub GitHub
	Lang   string
}

func (c Catalog) detailQuery() url.Values {
	q := url.Values{}
	if c.Lang != "" {
		q.Set("lang", c.Lang)
	}
	return q
}

func ParseReference(ref string) (id, version string, err error) {
	id, version, hasVersion := strings.Cut(ref, "@")
	namespace, _, _ := strings.Cut(id, "/")
	if !componentID.MatchString(id) || namespace == "gh" {
		return "", "", fmt.Errorf("use a component ID in the form source/name")
	}
	if hasVersion {
		if _, err := semver.StrictNewVersion(version); err != nil {
			return "", "", fmt.Errorf("invalid component version %q: %w", version, err)
		}
	}
	return id, version, nil
}

func Curated(id string) bool {
	ns, _, _ := strings.Cut(id, "/")
	return ns == "official" || ns == "community"
}

func (c Catalog) Lookup(ctx context.Context, id, exact string, constraints *semver.Constraints) (CatalogDetail, error) {
	if !Curated(id) {
		return CatalogDetail{}, fmt.Errorf("%s requires an account source and tag authorization", id)
	}
	var entry CatalogDetail
	q := c.detailQuery()
	if exact != "" {
		q.Set("version", exact)
	}
	if err := c.Site.SiteGet(ctx, "/components/"+id, q, &entry, true); err != nil {
		return entry, err
	}
	if entry.ID != id || exact != "" && entry.Version != exact {
		return entry, errors.New("catalog response does not match the requested component")
	}
	if constraints == nil {
		return entry, nil
	}
	v, err := semver.StrictNewVersion(entry.Version)
	if err == nil && constraints.Check(v) {
		return entry, nil
	}
	return c.matchHistory(ctx, entry, constraints)
}

func (c Catalog) matchHistory(ctx context.Context, entry CatalogDetail, constraints *semver.Constraints) (CatalogDetail, error) {
	var versions []*semver.Version
	for _, past := range entry.Versions {
		version, err := semver.StrictNewVersion(past.Version)
		if err == nil && constraints.Check(version) {
			versions = append(versions, version)
		}
	}
	slices.SortFunc(versions, func(a, b *semver.Version) int { return b.Compare(a) })
	if len(versions) == 0 {
		return CatalogDetail{}, fmt.Errorf("%s: no published version matches %s", entry.ID, constraints)
	}
	return c.Lookup(ctx, entry.ID, versions[0].Original(), nil)
}

func (c Catalog) Search(ctx context.Context, query url.Values) (CatalogPage, error) {
	name := query.Get("source")
	if name != "" && name != "official" && name != "community" {
		source, _, err := c.findSource(ctx, name)
		if err != nil {
			return CatalogPage{}, err
		}
		return c.personalPage(ctx, source, query)
	}
	var page CatalogPage
	if err := c.Site.SiteGet(ctx, "/components", query, &page, true); err != nil {
		return page, err
	}
	if name != "" || c.Site.Token == nil {
		return page, nil
	}
	token, err := c.Site.Token(ctx)
	if errors.Is(err, api.ErrNoToken) || token == "" && err == nil {
		return page, nil
	}
	if err != nil {
		return page, err
	}
	sources, err := c.Sources(ctx)
	if err != nil {
		page.Warnings = append(page.Warnings, "Other sources could not be read: "+err.Error())
		return page, nil
	}
	for _, source := range sources.Items {
		if source.Blocked {
			continue
		}
		items, err := c.personalPage(ctx, source, query)
		if err != nil {
			page.Warnings = append(page.Warnings, source.Name+": "+err.Error())
			continue
		}
		page.Items = append(page.Items, items.Items...)
		page.HasNext = page.HasNext || items.HasNext
	}
	return page, nil
}

// CheckDependencies confirms that every curated dependency resolves to a
// currently published version. The local checker also runs without a catalog.
func (c Catalog) CheckDependencies(ctx context.Context, dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	var source Source
	if err := readManifest(root, SourceFile, "hearthroom-source", &source); err != nil {
		return err
	}
	for _, componentDir := range source.Components {
		var manifest Manifest
		if err := readManifest(root, componentDir+"/"+ComponentFile, "component", &manifest); err != nil {
			return err
		}
		for id, version := range manifest.Requires.Components {
			rule, err := semver.NewConstraint(version)
			if err != nil {
				return err
			}
			if _, err := c.Lookup(ctx, id, "", rule); err != nil {
				return fmt.Errorf("%s dependency %s: %w", manifest.ID, id, err)
			}
		}
	}
	return nil
}
