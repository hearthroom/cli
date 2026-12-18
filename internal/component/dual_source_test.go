package component_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/api"
	"github.com/hearthroom/cli/internal/component"
)

func dualSourceFixtureEntries() []component.CatalogEntry {
	commit := strings.Repeat("a", 40)
	return []component.CatalogEntry{
		{
			ID: "official/game-core", Version: "1.0.8", Source: "github:hearthroom/components",
			Directory: "components/game-core", Commit: commit, Rating: "G", License: "MIT",
			Title: "遊戲規則與存檔核心", Summary: "官方穩定核心。",
			Keywords: []string{"規則引擎", "存檔", "重播"},
		},
		{
			ID: "community/game-core", Version: "1.0.8", Source: "github:hearthroom/components-community",
			Directory: "components/game-core", Commit: commit, Rating: "G", License: "MIT",
			Title: "遊戲規則與存檔核心（社群前沿）", Summary: "社群迭代核心。",
			Keywords: []string{"規則引擎", "存檔", "重播"},
		},
		{
			ID: "official/multi-context-table", Version: "1.1.0", Source: "github:hearthroom/components",
			Directory: "components/multi-context-table", Commit: commit, Rating: "G", License: "MIT",
			Title: "多 AI 獨立記憶牌桌", Summary: "狼人殺與圓桌。",
			Keywords: []string{"狼人殺", "圓桌"},
		},
		{
			ID: "community/ai-player-roster", Version: "1.0.1", Source: "github:hearthroom/components-community",
			Directory: "components/ai-player-roster", Commit: commit, Rating: "G", License: "MIT",
			Title: "AI 玩家席位大廳", Summary: "開局選模型與觀戰。",
			Keywords: []string{"AI席位", "狼人殺", "選模型"},
		},
		{
			ID: "community/virtual-input", Version: "1.0.1", Source: "github:hearthroom/components-community",
			Directory: "components/virtual-input", Commit: commit, Rating: "G", License: "MIT",
			Title: "觸控與鍵鼠輸入", Summary: "手機搖桿與電腦改鍵。",
			Keywords: []string{"手機搖桿", "虛擬搖桿"},
		},
		{
			ID: "community/adv-kit", Version: "1.0.0", Source: "github:hearthroom/components-community",
			Directory: "components/adv-kit", Commit: commit, Rating: "G", License: "MIT",
			Title: "視覺小說劇情套件", Summary: "立繪、轉場、圖鑑與回溯。",
			Keywords: []string{"視覺小說", "立繪", "CG圖鑑"},
		},
	}
}

func TestSearchCommunityMatchesRecipes(t *testing.T) {
	entries := dualSourceFixtureEntries()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/v1/components" {
			http.NotFound(w, r)
			return
		}
		src := r.URL.Query().Get("source")
		var filtered []component.CatalogEntry
		for _, e := range entries {
			if src == "" || strings.HasPrefix(e.ID, src+"/") {
				filtered = append(filtered, e)
			}
		}
		_ = json.NewEncoder(w).Encode(component.CatalogPage{Items: filtered, Limit: 100})
	}))
	defer srv.Close()

	cat := component.Catalog{Site: api.New(srv.URL, srv.URL, "test", nil), GitHub: component.GitHub{HTTP: srv.Client()}}

	// Community search for 狼人殺 must match werewolf-table (which includes community/ai-player-roster).
	page, err := cat.Search(context.Background(), url.Values{"source": {"community"}, "q": {"狼人殺"}, "limit": {"10"}})
	if err != nil {
		t.Fatalf("community search failed: %v", err)
	}
	foundWerewolf := false
	for _, rec := range page.Recipes {
		if rec.ID == "werewolf-table" {
			foundWerewolf = true
			hasCommunityRoster := false
			for _, id := range rec.Components {
				if id == "community/ai-player-roster" {
					hasCommunityRoster = true
				}
			}
			if !hasCommunityRoster {
				t.Fatalf("werewolf-table missing community/ai-player-roster: %v", rec.Components)
			}
		}
	}
	if !foundWerewolf {
		t.Fatalf("expected werewolf-table recipe in --source community search, got %+v", page.Recipes)
	}

	// Official-only search for visual novel must NOT include visual-novel recipe (all community components).
	offPage, err := cat.Search(context.Background(), url.Values{"source": {"official"}, "q": {"視覺小說"}, "limit": {"10"}})
	if err != nil {
		t.Fatalf("official search failed: %v", err)
	}
	for _, rec := range offPage.Recipes {
		if rec.ID == "visual-novel" {
			t.Fatalf("official-only search should exclude community-only recipe visual-novel")
		}
	}
}

func TestGuideBareNameResolution(t *testing.T) {
	entries := dualSourceFixtureEntries()
	byID := map[string]component.CatalogEntry{}
	for _, e := range entries {
		byID[e.ID] = e
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/components" {
			_ = json.NewEncoder(w).Encode(component.CatalogPage{Items: entries, Limit: 100})
			return
		}
		if id, ok := strings.CutPrefix(r.URL.Path, "/v1/components/"); ok {
			if e, exists := byID[id]; exists {
				_ = json.NewEncoder(w).Encode(component.CatalogDetail{CatalogEntry: e})
				return
			}
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	cat := component.Catalog{Site: api.New(srv.URL, srv.URL, "test", nil), GitHub: component.GitHub{HTTP: srv.Client()}}

	// Bare community-only component resolves to community/virtual-input.
	vi, err := cat.BuildGuide(context.Background(), "virtual-input", component.GuideOptions{Lang: "zh-Hant"})
	if err != nil {
		t.Fatalf("guide virtual-input failed: %v", err)
	}
	if vi.Kind != "component" || len(vi.Ready) != 1 || vi.Ready[0].ID != "community/virtual-input" {
		t.Fatalf("expected community/virtual-input, got %+v", vi)
	}

	// Bare dual-source core component defaults to official/game-core and hints community/game-core.
	gc, err := cat.BuildGuide(context.Background(), "game-core", component.GuideOptions{Lang: "zh-Hant"})
	if err != nil {
		t.Fatalf("guide game-core failed: %v", err)
	}
	if gc.Kind != "component" || len(gc.Ready) != 1 || gc.Ready[0].ID != "official/game-core" {
		t.Fatalf("expected official/game-core, got %+v", gc)
	}
	hasCommunityHint := false
	for _, w := range gc.Warnings {
		if strings.Contains(w, "community/game-core") {
			hasCommunityHint = true
		}
	}
	if !hasCommunityHint {
		t.Fatalf("expected dual-source hint mentioning community/game-core in warnings, got %v", gc.Warnings)
	}

	// Explicit community/game-core resolves to community/game-core.
	cgc, err := cat.BuildGuide(context.Background(), "community/game-core", component.GuideOptions{Lang: "zh-Hant"})
	if err != nil {
		t.Fatalf("guide community/game-core failed: %v", err)
	}
	if cgc.Kind != "component" || len(cgc.Ready) != 1 || cgc.Ready[0].ID != "community/game-core" {
		t.Fatalf("expected community/game-core, got %+v", cgc)
	}

	// Bare planned component not live falls through to its canonical recipe.
	planned, err := cat.BuildGuide(context.Background(), "ai-director", component.GuideOptions{Lang: "zh-Hant"})
	if err != nil {
		t.Fatalf("guide ai-director failed: %v", err)
	}
	if planned.Kind != "recipe" || planned.Recipe == nil || planned.Recipe.ID != "doomsday-reigns" {
		t.Fatalf("expected doomsday-reigns recipe fallback for planned ai-director, got %+v", planned)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPlanRejectsDualSourceSameComponentConflict(t *testing.T) {
	const commit = "1111111111111111111111111111111111111111"
	const code = "export const ok = 1;\n"
	hexSHA := func(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
	codeHash := hexSHA(code)

	makeManifest := func(id, version string, deps map[string]string) string {
		depJSON, _ := json.Marshal(deps)
		return fmt.Sprintf(`{"id":%q,"version":%q,"kind":"core","engine":"none","rating":"G","title":{"en":"T","zh-Hant":"T"},"summary":{"en":"S","zh-Hant":"S"},"license":"MIT","authors":["demo"],"cover":"media/cover.webp","entry":"dist/index.mjs","requires":{"protocol":2,"capabilities":[],"components":%s},"files":[{"path":"dist/index.mjs","bytes":%d,"sha256":%q}],"provides":{"commands":[],"events":[],"contexts":[],"tools":[],"variables":null},"saveVersion":1,"agentGuide":"AGENTS.md"}`,
			id, version, string(depJSON), len(code), codeHash)
	}

	manifests := map[string]struct {
		repo, dir, version, raw string
	}{
		"official/game-core":      {"hearthroom/components", "components/game-core", "1.0.8", makeManifest("official/game-core", "1.0.8", map[string]string{})},
		"community/game-core":     {"hearthroom/components-community", "components/game-core", "1.0.8", makeManifest("community/game-core", "1.0.8", map[string]string{})},
		"community/engine-phaser": {"hearthroom/components-community", "components/engine-phaser", "1.0.3", makeManifest("community/engine-phaser", "1.0.3", map[string]string{"community/game-core": "^1.0.8"})},
		"community/game-barrier":  {"hearthroom/components-community", "components/game-barrier", "1.1.4", makeManifest("community/game-barrier", "1.1.4", map[string]string{"official/game-core": "^1.0.0"})},
	}

	httpClient := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Host {
		case "site.test":
			if id, ok := strings.CutPrefix(req.URL.Path, "/v1/components/"); ok {
				if m, exists := manifests[id]; exists {
					entry := component.CatalogDetail{
						CatalogEntry: component.CatalogEntry{
							ID:             id,
							Version:        m.version,
							Source:         "github:" + m.repo,
							Directory:      m.dir,
							Commit:         commit,
							ManifestSHA256: hexSHA(m.raw),
							Rating:         "G",
							License:        "MIT",
						},
					}
					body, _ := json.Marshal(entry)
					return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
				}
			}
		case "raw.githubusercontent.com":
			for _, m := range manifests {
				prefix := "/" + m.repo + "/" + commit + "/" + m.dir + "/"
				if req.URL.Path == prefix+"component.json" {
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(m.raw))}, nil
				}
				if req.URL.Path == prefix+"dist/index.mjs" {
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(code))}, nil
				}
			}
		}
		return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader(`{"error":"not_found"}`))}, nil
	})}
	client := api.New("https://provider.test", "https://site.test", "test", nil)
	client.HTTP = httpClient
	cat := component.Catalog{Site: client, GitHub: component.GitHub{HTTP: httpClient}}

	// 1. Non-conflicting cross-source install: community/game-barrier + official/game-core passes.
	lock, _, err := cat.Plan(context.Background(), component.EmptyLock(), []string{"community/game-barrier"}, false)
	if err != nil {
		t.Fatalf("expected community/game-barrier + official/game-core to pass, got: %v", err)
	}
	if len(lock.Components) != 2 {
		t.Fatalf("expected 2 locked components, got %d", len(lock.Components))
	}

	// 2. Adding community/game-core onto a lock that already has official/game-core must fail clearly.
	if _, _, err := cat.Plan(context.Background(), lock, []string{"community/game-core"}, false); err == nil ||
		!strings.Contains(err.Error(), "official/game-core") || !strings.Contains(err.Error(), "community/game-core") {
		t.Fatalf("expected clear dual-source conflict error, got: %v", err)
	}

	// 3. Single-command install of both official/game-core and community/game-core must fail clearly.
	if _, _, err := cat.Plan(context.Background(), component.EmptyLock(), []string{"official/game-core", "community/game-core"}, false); err == nil ||
		!strings.Contains(err.Error(), "official/game-core") || !strings.Contains(err.Error(), "community/game-core") {
		t.Fatalf("expected clear dual-source conflict error, got: %v", err)
	}

	// 4. Transitive conflict: lock has official/game-core, adding community/engine-phaser (depends on community/game-core) must fail.
	if _, _, err := cat.Plan(context.Background(), lock, []string{"community/engine-phaser"}, false); err == nil ||
		!strings.Contains(err.Error(), "official/game-core") || !strings.Contains(err.Error(), "community/game-core") {
		t.Fatalf("expected transitive dual-source conflict error, got: %v", err)
	}
}

func TestBuildGuideBareNameSurfacesNon404Errors(t *testing.T) {
	// 1. A 5xx error on official/game-core must NOT silently fall back to community/game-core.
	client500 := api.New("https://provider.test", "https://site.test", "test", nil)
	client500.HTTP = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/v1/components/official/game-core":
			return &http.Response{
				StatusCode: http.StatusInternalServerError,
				Header:     http.Header{"Content-Type": {"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"error":"catalog_unavailable"}`)),
			}, nil
		case "/v1/components/community/game-core":
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"id":"community/game-core","version":"1.0.9","title":"Game Core","summary":"Community core"}`)),
			}, nil
		default:
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(`{"error":"not_found"}`))}, nil
		}
	})}
	cat500 := component.Catalog{Site: client500}
	if guide, err := cat500.BuildGuide(context.Background(), "game-core", component.GuideOptions{Lang: "en"}); err == nil {
		t.Fatalf("expected HTTP 500 error instead of silent fallback to %v", guide.Ready)
	}

	// 2. An invalid agentGuide path on official/<name> must be surfaced rather than falling through to community/<name>.
	clientBadGuide := api.New("https://provider.test", "https://site.test", "test", nil)
	clientBadGuide.HTTP = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/v1/components/official/evil":
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"id":"official/evil","version":"1.0.0","title":"Evil","manifest":{"agentGuide":"../secret.md"}}`)),
			}, nil
		case "/v1/components/community/evil":
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"id":"community/evil","version":"1.0.0","title":"Community Evil"}`)),
			}, nil
		default:
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(`{"error":"not_found"}`))}, nil
		}
	})}
	catBadGuide := component.Catalog{Site: clientBadGuide}
	if _, err := catBadGuide.BuildGuide(context.Background(), "evil", component.GuideOptions{Lang: "en"}); err == nil ||
		!strings.Contains(err.Error(), "invalid agentGuide") {
		t.Fatalf("expected invalid agentGuide error, got: %v", err)
	}
}
