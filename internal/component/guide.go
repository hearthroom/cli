package component

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/hearthroom/cli/internal/api"
	"github.com/hearthroom/cli/internal/gamecontract"
)

const agentGuideLimit = 64 << 10

var (
	bareComponentName    = regexp.MustCompile(`^[a-z0-9-]{2,48}$`)
	errComponentNotFound = errors.New("component not found")
)

type GuideOptions struct {
	Lang      string
	CardDir   string
	SourceDir string
	Offline   bool
}

type GuideComponent struct {
	ID               string   `json:"id"`
	Version          string   `json:"version,omitempty"`
	Title            string   `json:"title,omitempty"`
	Summary          string   `json:"summary,omitempty"`
	Keywords         []string `json:"keywords,omitempty"`
	Role             string   `json:"role,omitempty"`
	Optional         bool     `json:"optional,omitempty"`
	Ready            bool     `json:"ready"`
	InstallCmd       string   `json:"installCmd,omitempty"`
	AgentGuidePath   string   `json:"agentGuidePath,omitempty"`
	AgentGuide       string   `json:"agentGuide,omitempty"`
	AgentGuideSource string   `json:"agentGuideSource,omitempty"`
	AgentGuideError  string   `json:"agentGuideError,omitempty"`
}

type Guide struct {
	Query    string           `json:"query"`
	Kind     string           `json:"kind"` // "component" | "recipe" | "components"
	Recipe   *RecipeMatch     `json:"recipe,omitempty"`
	Engine   string           `json:"engine,omitempty"`
	InitCmd  string           `json:"initCmd,omitempty"`
	Wiring   string           `json:"wiring,omitempty"`
	Ready    []GuideComponent `json:"ready"`
	Planned  []GuideComponent `json:"planned,omitempty"`
	Warnings []string         `json:"warnings,omitempty"`
}

// BuildGuide resolves a component ID, recipe ID, or natural-language author idea into
// a unified guide whose wiring comes from the canonical recipe catalog and whose
// per-component examples come live from each component's own AGENTS.md.
func (c Catalog) BuildGuide(ctx context.Context, query string, opts GuideOptions) (Guide, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return Guide{}, errors.New("pass a component ID, recipe ID, or game idea (or --list to browse recipes)")
	}
	c.Lang = opts.Lang

	// 1. Direct component ID lookup (explicit "source/name[@version]" or bare "virtual-input" / "game-core").
	cat, catErr := Recipes()
	if id, version, err := ParseReference(query); err == nil {
		guide, err := c.buildComponentGuide(ctx, query, id, version, opts)
		if err == nil {
			return guide, nil
		}
		// Surface lookup errors immediately for pinned @version or unknown explicit IDs.
		// Only a known planned component without a live release falls through to
		// canonical recipes; a rate limit or an outage is not a missing release.
		_, isKnownRecipeComp := cat.ComponentKeywords[id]
		if version != "" || !isKnownRecipeComp || !isComponentNotFound(err) {
			return Guide{}, err
		}
	} else if bare := strings.ToLower(query); bareComponentName.MatchString(bare) && !isExactRecipeID(cat, bare) {
		guide, ok, err := c.resolveBareComponentGuide(ctx, query, bare, opts)
		if err != nil {
			return Guide{}, err
		}
		if ok {
			return guide, nil
		}
	}

	// 2. Match canonical recipe by exact ID, planned component membership, or natural-language wish.
	if catErr != nil {
		return Guide{}, catErr
	}
	matchedRecipe, matchMeta := findBestRecipe(cat, query, opts.Lang)
	liveMap, warnings := c.loadCatalogMap(ctx, opts)

	if matchedRecipe != nil {
		guide := Guide{
			Query:    query,
			Kind:     "recipe",
			Recipe:   matchMeta,
			Engine:   matchedRecipe.Engine,
			InitCmd:  fmt.Sprintf("hearthroom game init my-game --engine %s", matchedRecipe.Engine),
			Wiring:   matchedRecipe.Wiring.Pick(opts.Lang),
			Ready:    []GuideComponent{},
			Warnings: warnings,
		}
		for _, rc := range matchedRecipe.Components {
			item := GuideComponent{
				ID:       rc.ID,
				Role:     rc.Role.Pick(opts.Lang),
				Optional: rc.Optional,
				Keywords: cat.ComponentKeywords[rc.ID],
			}
			if live, ok := liveMap[rc.ID]; ok {
				item.Ready = true
				item.Version = live.Version
				item.Title = live.Title
				item.Summary = live.Summary
				if len(live.Keywords) > 0 {
					item.Keywords = live.Keywords
				}
				item.InstallCmd = fmt.Sprintf("hearthroom component add %s --dir my-game", live.ID)
				guide.Ready = append(guide.Ready, item)
			} else {
				guide.Planned = append(guide.Planned, item)
			}
		}
		c.populateAgentGuides(ctx, guide.Ready, liveMap, opts)
		return guide, nil
	}

	// 3. Fallback: match top components directly if query didn't match a named recipe.
	items := make([]CatalogEntry, 0, len(liveMap))
	for _, e := range liveMap {
		items = append(items, e)
	}
	ranked := RankSearch(query, items, nil, 3, 0, warnings)
	if len(ranked.Items) == 0 {
		return Guide{}, fmt.Errorf("no matching recipe or component for %q; run \"hearthroom component guide --list\" to see available recipes", query)
	}
	guide := Guide{
		Query:    query,
		Kind:     "components",
		Ready:    make([]GuideComponent, 0, len(ranked.Items)),
		Warnings: ranked.Warnings,
	}
	for _, live := range ranked.Items {
		guide.Ready = append(guide.Ready, GuideComponent{
			ID:         live.ID,
			Version:    live.Version,
			Title:      live.Title,
			Summary:    live.Summary,
			Keywords:   live.Keywords,
			Ready:      true,
			InstallCmd: fmt.Sprintf("hearthroom component add %s --dir my-game", live.ID),
		})
	}
	c.populateAgentGuides(ctx, guide.Ready, liveMap, opts)
	return guide, nil
}

func findBestRecipe(cat RecipeCatalog, query, lang string) (*Recipe, *RecipeMatch) {
	normQ := NormalizeQuery(query)
	toMatch := func(r *Recipe) *RecipeMatch {
		ids := make([]string, 0, len(r.Components))
		for _, rc := range r.Components {
			ids = append(ids, rc.ID)
		}
		return &RecipeMatch{
			ID: r.ID, Title: r.Title.Pick(lang), Wish: r.Wish.Pick(lang),
			Engine: r.Engine, GuideCmd: "hearthroom component guide " + r.ID, Components: ids,
		}
	}
	for i := range cat.Recipes {
		if cat.Recipes[i].ID == normQ {
			return &cat.Recipes[i], toMatch(&cat.Recipes[i])
		}
	}
	if matches := MatchRecipes(query, 1, lang); len(matches) > 0 {
		m := matches[0]
		for i := range cat.Recipes {
			if cat.Recipes[i].ID == m.ID {
				return &cat.Recipes[i], &m
			}
		}
	}
	// If the user asked for a planned component name (e.g. "ai-director", "community/ai-director", or "official/game-core"),
	// find the first recipe that uses it so they still receive concrete guidance & fallback wiring.
	targetID := strings.ToLower(strings.TrimSpace(query))
	matchesTarget := func(compID string) bool {
		if strings.Contains(targetID, "/") {
			return compID == targetID
		}
		return compID == "official/"+targetID || compID == "community/"+targetID
	}
	for i := range cat.Recipes {
		for _, rc := range cat.Recipes[i].Components {
			if matchesTarget(rc.ID) {
				return &cat.Recipes[i], toMatch(&cat.Recipes[i])
			}
		}
	}
	return nil, nil
}

func isExactRecipeID(cat RecipeCatalog, norm string) bool {
	for i := range cat.Recipes {
		if cat.Recipes[i].ID == norm {
			return true
		}
	}
	return false
}

func isComponentNotFound(err error) bool {
	return errors.Is(err, errComponentNotFound) || api.IsStatus(err, http.StatusNotFound)
}

func (c Catalog) resolveBareComponentGuide(ctx context.Context, query, bare string, opts GuideOptions) (Guide, bool, error) {
	officialID := "official/" + bare
	communityID := "community/" + bare
	guide, err := c.buildComponentGuide(ctx, query, officialID, "", opts)
	if err == nil {
		if ok, err := c.hasComponentEntry(ctx, communityID, opts); err != nil {
			guide.Warnings = append(guide.Warnings, fmt.Sprintf("Could not check whether the community source also provides %s: %v", communityID, err))
		} else if ok {
			guide.Warnings = append(guide.Warnings, fmt.Sprintf("Community source also provides %s (latest iteration line); pass %s explicitly to inspect or install it.", communityID, communityID))
		}
		return guide, true, nil
	}
	if !isComponentNotFound(err) {
		return Guide{}, false, err
	}
	guide, err = c.buildComponentGuide(ctx, query, communityID, "", opts)
	if err == nil {
		return guide, true, nil
	}
	if !isComponentNotFound(err) {
		return Guide{}, false, err
	}
	return Guide{}, false, nil
}

func (c Catalog) hasComponentEntry(ctx context.Context, id string, opts GuideOptions) (bool, error) {
	if opts.SourceDir != "" {
		if _, _, ok := readLocalSourceEntry(opts.SourceDir, id, opts.Lang); ok {
			return true, nil
		}
	}
	if !opts.Offline && c.Site != nil && Curated(id) {
		_, err := c.Lookup(ctx, id, "", nil)
		if err != nil && !isComponentNotFound(err) {
			return false, err
		}
		return err == nil, nil
	}
	return false, nil
}

func (c Catalog) buildComponentGuide(ctx context.Context, query, id, version string, opts GuideOptions) (Guide, error) {
	var entry CatalogEntry
	var agentGuidePath string

	if opts.SourceDir != "" && version == "" {
		if e, guidePath, ok := readLocalSourceEntry(opts.SourceDir, id, opts.Lang); ok {
			entry, agentGuidePath = e, guidePath
		}
	}
	if entry.ID == "" && !opts.Offline && c.Site != nil {
		var detail CatalogDetail
		var err error
		if Curated(id) {
			detail, err = c.Lookup(ctx, id, version, nil)
		} else if version == "" {
			detail, err = c.ShowPersonal(ctx, id)
		} else {
			detail, err = c.LookupPersonal(ctx, id, version, nil, nil)
		}
		if err != nil {
			return Guide{}, err
		}
		entry = detail.CatalogEntry
		if len(detail.Manifest) > 0 {
			var m Manifest
			if json.Unmarshal(detail.Manifest, &m) == nil && m.AgentGuide != "" {
				if !gamecontract.RelativePath(m.AgentGuide) {
					return Guide{}, fmt.Errorf("%s: invalid agentGuide path %q", id, m.AgentGuide)
				}
				agentGuidePath = m.AgentGuide
			}
		}
	}
	if entry.ID == "" {
		return Guide{}, fmt.Errorf("%w: %s in catalog or local source", errComponentNotFound, id)
	}
	if agentGuidePath == "" {
		agentGuidePath = "AGENTS.md"
	}

	comp := GuideComponent{
		ID:             entry.ID,
		Version:        entry.Version,
		Title:          entry.Title,
		Summary:        entry.Summary,
		Keywords:       entry.Keywords,
		Ready:          true,
		InstallCmd:     fmt.Sprintf("hearthroom component add %s --dir my-game", entry.ID),
		AgentGuidePath: agentGuidePath,
	}
	c.fetchOneAgentGuide(ctx, &comp, entry, opts)
	return Guide{
		Query: query,
		Kind:  "component",
		Ready: []GuideComponent{comp},
	}, nil
}

func (c Catalog) loadCatalogMap(ctx context.Context, opts GuideOptions) (map[string]CatalogEntry, []string) {
	result := map[string]CatalogEntry{}
	var warnings []string

	if opts.SourceDir != "" {
		for id, entry := range readLocalSourceMap(opts.SourceDir, opts.Lang) {
			result[id] = entry
		}
	}
	if !opts.Offline && c.Site != nil {
		q := url.Values{"limit": {"100"}, "offset": {"0"}}
		if opts.Lang != "" {
			q.Set("lang", opts.Lang)
		}
		var page CatalogPage
		if err := c.siteGet(ctx, "/components", q, &page); err != nil {
			showing := "recipe blueprint without live availability"
			if len(result) > 0 {
				showing = "only what the local source provides"
			}
			warnings = append(warnings, "Catalog could not be reached ("+err.Error()+"); showing "+showing+".")
		} else {
			for _, item := range page.Items {
				result[item.ID] = item
			}
		}
	}
	return result, warnings
}

func (c Catalog) populateAgentGuides(ctx context.Context, items []GuideComponent, liveMap map[string]CatalogEntry, opts GuideOptions) {
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i := range items {
		entry, ok := liveMap[items[i].ID]
		if !ok {
			continue
		}
		wg.Add(1)
		go func(idx int, e CatalogEntry) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			fetchCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			c.fetchOneAgentGuide(fetchCtx, &items[idx], e, opts)
		}(i, entry)
	}
	wg.Wait()
}

func safeJoinedRelative(dir, rel string) (string, bool) {
	if !gamecontract.RelativePath(dir) || !gamecontract.RelativePath(rel) {
		return "", false
	}
	joined := path.Join(dir, rel)
	if !gamecontract.RelativePath(joined) {
		return "", false
	}
	return joined, true
}

func readBoundedLocal(rootDir, rel string, max int64) ([]byte, error) {
	if !gamecontract.RelativePath(rel) {
		return nil, fmt.Errorf("invalid relative path %q", rel)
	}
	root, err := os.OpenRoot(rootDir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return readLocal(root, rel, max)
}

func (c Catalog) fetchOneAgentGuide(ctx context.Context, item *GuideComponent, entry CatalogEntry, opts GuideOptions) {
	guidePath := item.AgentGuidePath
	if guidePath == "" {
		guidePath = "AGENTS.md"
	}
	item.AgentGuidePath = guidePath
	if !gamecontract.RelativePath(guidePath) {
		item.AgentGuideError = fmt.Sprintf("invalid agentGuide path %q", guidePath)
		return
	}

	// 1. Local source checkout if provided (--source-dir), confined via os.OpenRoot + 64 KiB cap.
	if opts.SourceDir != "" && entry.Directory != "" {
		if rel, ok := safeJoinedRelative(entry.Directory, guidePath); ok {
			if data, err := readBoundedLocal(opts.SourceDir, rel, agentGuideLimit); err == nil {
				item.AgentGuide = strings.TrimSpace(string(data))
				item.AgentGuideSource = rel
				return
			}
		}
	}

	// 2. Installed card folder if provided (--dir), confined via os.OpenRoot + 64 KiB cap.
	if opts.CardDir != "" {
		if lock, err := LoadLock(opts.CardDir); err == nil {
			if locked := existingItem(lock, entry.ID); locked != nil {
				if rel, ok := safeJoinedRelative(locked.Dir, guidePath); ok {
					if data, err := readBoundedLocal(opts.CardDir, rel, agentGuideLimit); err == nil {
						item.AgentGuide = strings.TrimSpace(string(data))
						item.AgentGuideSource = rel
						return
					}
				}
			}
		}
	}

	if opts.Offline {
		item.AgentGuideError = "offline mode: pass --source-dir to read AGENTS.md locally"
		return
	}

	// 3. Live GitHub raw fetch at the catalog's exact pinned commit (no duplicate copy).
	if entry.Source != "" && entry.Commit != "" && entry.Directory != "" {
		rel, ok := safeJoinedRelative(entry.Directory, guidePath)
		if !ok {
			item.AgentGuideError = fmt.Sprintf("invalid component path %q/%q", entry.Directory, guidePath)
			return
		}
		data, err := c.GitHub.File(ctx, entry.Source, entry.Commit, rel, agentGuideLimit)
		if err == nil {
			item.AgentGuide = strings.TrimSpace(string(data))
			item.AgentGuideSource = fmt.Sprintf("%s@%s/%s", entry.Source, entry.Commit[:min(len(entry.Commit), 7)], rel)
			return
		}
		// If default AGENTS.md was not found, look up manifest.agentGuide via catalog detail once.
		if guidePath == "AGENTS.md" && c.Site != nil && Curated(entry.ID) {
			if detail, derr := c.Lookup(ctx, entry.ID, entry.Version, nil); derr == nil && len(detail.Manifest) > 0 {
				var m Manifest
				if json.Unmarshal(detail.Manifest, &m) == nil && m.AgentGuide != "" && m.AgentGuide != "AGENTS.md" {
					if rel2, ok2 := safeJoinedRelative(entry.Directory, m.AgentGuide); ok2 {
						item.AgentGuidePath = m.AgentGuide
						if data2, err2 := c.GitHub.File(ctx, entry.Source, entry.Commit, rel2, agentGuideLimit); err2 == nil {
							item.AgentGuide = strings.TrimSpace(string(data2))
							item.AgentGuideSource = fmt.Sprintf("%s@%s/%s", entry.Source, entry.Commit[:min(len(entry.Commit), 7)], rel2)
							return
						}
					}
				}
			}
		}
		item.AgentGuideError = err.Error()
		return
	}
	item.AgentGuideError = "component source commit unavailable"
}

func readLocalSourceMap(sourceDir, lang string) map[string]CatalogEntry {
	out := map[string]CatalogEntry{}
	raw, err := readBoundedLocal(sourceDir, IndexFile, IndexLimit)
	if err != nil {
		return out
	}
	var idx Index
	if json.Unmarshal(raw, &idx) != nil {
		return out
	}
	for _, item := range idx.Components {
		if !gamecontract.RelativePath(item.Dir) {
			continue
		}
		out[item.ID] = CatalogEntry{
			ID:        item.ID,
			Version:   item.Version,
			Directory: item.Dir,
			Rating:    item.Rating,
			License:   item.License,
			Title:     LocalizedText(item.Title).Pick(lang),
			Summary:   LocalizedText(item.Summary).Pick(lang),
			Keywords:  item.Keywords,
		}
	}
	return out
}

func readLocalSourceEntry(sourceDir, id, lang string) (CatalogEntry, string, bool) {
	entries := readLocalSourceMap(sourceDir, lang)
	entry, ok := entries[id]
	if !ok {
		return CatalogEntry{}, "", false
	}
	guidePath := "AGENTS.md"
	if rel, ok := safeJoinedRelative(entry.Directory, ComponentFile); ok {
		if raw, err := readBoundedLocal(sourceDir, rel, IndexLimit); err == nil {
			var m Manifest
			if json.Unmarshal(raw, &m) == nil && m.AgentGuide != "" && gamecontract.RelativePath(m.AgentGuide) {
				guidePath = m.AgentGuide
			}
		}
	}
	return entry, guidePath, true
}
