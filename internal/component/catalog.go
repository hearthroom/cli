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
	Keywords       []string        `json:"keywords,omitempty"`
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
	Recipes  []RecipeMatch  `json:"recipes,omitempty"`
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

func CuratedRepository(source string) (string, error) {
	switch source {
	case "official":
		return "hearthroom/components", nil
	case "community":
		return "hearthroom/components-community", nil
	default:
		return "", fmt.Errorf("unsupported curated source %q", source)
	}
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
	if err := c.siteGet(ctx, "/components/"+id, q, &entry); err != nil {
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

var errNoMatchingVersion = errors.New("no published version matches")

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
		return CatalogDetail{}, fmt.Errorf("%s: %w %s", entry.ID, errNoMatchingVersion, constraints)
	}
	return c.Lookup(ctx, entry.ID, versions[0].Original(), nil)
}

func (c Catalog) Search(ctx context.Context, query url.Values) (CatalogPage, error) {
	rawQ := strings.TrimSpace(query.Get("q"))
	name := query.Get("source")
	if name != "" && name != "official" && name != "community" {
		source, _, err := c.findSource(ctx, name)
		if err != nil {
			return CatalogPage{}, err
		}
		page, err := c.personalPage(ctx, source, query)
		if err != nil {
			return page, err
		}
		if rawQ != "" {
			return RankSearch(rawQ, page.Items, nil, parseLimit(query.Get("limit"), 24), parseOffset(query.Get("offset")), page.Warnings), nil
		}
		return page, nil
	}

	var page CatalogPage
	offset := parseOffset(query.Get("offset"))
	limit := parseLimit(query.Get("limit"), 24)
	if rawQ != "" {
		// Fetch the full catalog page without naive server-side substring filtering
		// so bilingual/CJK colloquial wishes, pagination, and recipe boosts stay consistent.
		broad := url.Values{}
		for _, k := range []string{"kind", "engine", "source", "lang"} {
			if v := query.Get(k); v != "" {
				broad.Set(k, v)
			}
		}
		broad.Set("limit", "100")
		broad.Set("offset", "0")
		if err := c.siteGet(ctx, "/components", broad, &page); err != nil {
			return page, err
		}
		if page.HasNext {
			var narrowed CatalogPage
			if err := c.siteGet(ctx, "/components", query, &narrowed); err != nil {
				page.Warnings = append(page.Warnings, "Some results may be missing: "+err.Error())
			} else {
				seen := make(map[string]bool, len(page.Items))
				for _, item := range page.Items {
					seen[item.ID] = true
				}
				for _, item := range narrowed.Items {
					if !seen[item.ID] {
						page.Items = append(page.Items, item)
					}
				}
			}
		}
	} else {
		if err := c.siteGet(ctx, "/components", query, &page); err != nil {
			return page, err
		}
	}

	if name == "" && c.Site.Token != nil {
		token, err := c.Site.Token(ctx)
		if err != nil && !errors.Is(err, api.ErrNoToken) {
			page.Warnings = append(page.Warnings, "Other sources could not be read: "+err.Error())
		}
		if err == nil && token != "" {
			sources, err := c.Sources(ctx)
			if err != nil {
				page.Warnings = append(page.Warnings, "Other sources could not be read: "+err.Error())
			} else {
				for _, source := range sources.Items {
					if source.Blocked() {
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
			}
		}
	}

	if rawQ != "" {
		recipes := MatchRecipes(rawQ, 0, c.Lang)
		if name == "official" || name == "community" {
			prefix := name + "/"
			filtered := recipes[:0]
			for _, r := range recipes {
				hasSource := false
				for _, compID := range r.Components {
					if strings.HasPrefix(compID, prefix) {
						hasSource = true
						break
					}
				}
				if hasSource {
					filtered = append(filtered, r)
				}
			}
			recipes = filtered
		}
		if query.Get("engine") != "" {
			wantEngine := query.Get("engine")
			filtered := recipes[:0]
			for _, r := range recipes {
				if r.Engine == wantEngine {
					filtered = append(filtered, r)
				}
			}
			recipes = filtered
		}
		if len(recipes) > 3 {
			recipes = recipes[:3]
		}
		return RankSearch(rawQ, page.Items, recipes, limit, offset, page.Warnings), nil
	}
	return page, nil
}

// CheckDependencies confirms that every curated dependency resolves to a
// currently published version in the target curated repository's public
// hearthroom-index.json (falling back to GitHub release tags when main has
// advanced past the requested SemVer range). It does not depend on gated
// platform endpoints so anonymous CI and external fork PRs can run it.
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
	indices := map[string]map[string]*semver.Version{}
	for _, componentDir := range source.Components {
		var manifest Manifest
		if err := readManifest(root, componentDir+"/"+ComponentFile, "component", &manifest); err != nil {
			return err
		}
		depIDs := make([]string, 0, len(manifest.Requires.Components))
		for id := range manifest.Requires.Components {
			depIDs = append(depIDs, id)
		}
		slices.Sort(depIDs)
		for _, id := range depIDs {
			version := manifest.Requires.Components[id]
			rule, err := semver.NewConstraint(version)
			if err != nil {
				return fmt.Errorf("%s dependency %s: %w", manifest.ID, id, err)
			}
			if !Curated(id) {
				return fmt.Errorf("%s dependency %s: only official and community dependencies are allowed", manifest.ID, id)
			}
			depSource, depName, _ := strings.Cut(id, "/")
			repo, err := CuratedRepository(depSource)
			if err != nil {
				return fmt.Errorf("%s dependency %s: %w", manifest.ID, id, err)
			}
			indexVersions, loaded := indices[depSource]
			if !loaded {
				idx, err := c.GitHub.PublicIndex(ctx, repo)
				if err != nil {
					return fmt.Errorf("%s dependency %s: %w", manifest.ID, id, err)
				}
				indexVersions = make(map[string]*semver.Version, len(idx.Components))
				for _, entry := range idx.Components {
					v, err := semver.StrictNewVersion(entry.Version)
					if err != nil {
						return fmt.Errorf("%s dependency %s: invalid version %q in %s %s: %w", manifest.ID, id, entry.Version, repo, IndexFile, err)
					}
					indexVersions[entry.ID] = v
				}
				indices[depSource] = indexVersions
			}
			latest, found := indexVersions[id]
			if !found {
				return fmt.Errorf("%s dependency %s: not published in %s (%s)", manifest.ID, id, repo, IndexFile)
			}
			if rule.Check(latest) {
				continue
			}
			if _, _, err := c.GitHub.ComponentTag(ctx, repo, depName, "", rule); err != nil {
				return fmt.Errorf("%s dependency %s: latest %s in %s does not match %s; tag fallback failed: %w", manifest.ID, id, latest.Original(), repo, version, err)
			}
		}
	}
	return nil
}
