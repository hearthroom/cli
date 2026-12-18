package component_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/api"
	"github.com/hearthroom/cli/internal/component"
)

func fixtureCatalogEntries() []component.CatalogEntry {
	commit := strings.Repeat("a", 40)
	return []component.CatalogEntry{
		{
			ID: "official/game-core", Version: "1.0.3", Source: "github:hearthroom/components",
			Directory: "components/game-core", Commit: commit, Rating: "G", License: "MIT",
			Title: "遊戲規則與存檔核心", Summary: "替遊戲管規則、存檔與重播，AI 操作也走同一套檢查，重整不怕掉進度。",
			Keywords: []string{"規則引擎", "存檔", "重播", "回合制", "AI呼叫", "game rules", "save", "replay"},
		},
		{
			ID: "official/engine-phaser", Version: "1.0.3", Source: "github:hearthroom/components",
			Directory: "components/engine-phaser", Commit: commit, Rating: "G", License: "MIT",
			Title: "Phaser 2D 遊戲引擎", Summary: "用 Phaser 4 做全頁 2D 畫面，自動處理縮放、暫停與音效解鎖，附港口範例。",
			Keywords: []string{"2D遊戲", "Phaser", "像素", "動作", "割草", "地牢", "物理碰撞", "鏡頭震動", "震動", "打擊感", "戰棋", "2d", "shake"},
		},
		{
			ID: "official/engine-three", Version: "1.0.2", Source: "github:hearthroom/components",
			Directory: "components/engine-three", Commit: commit, Rating: "G", License: "MIT",
			Title: "Three.js 3D 場景引擎", Summary: "用 Three.js 做全頁 3D 場景，自動處理鏡頭、點擊選取與資源釋放，附港口範例。",
			Keywords: []string{"3D遊戲", "Three.js", "3D場景", "鏡頭", "點擊拾取", "拍賣桌", "3d", "scene"},
		},
		{
			ID: "community/virtual-input", Version: "1.0.1", Source: "github:hearthroom/components-community",
			Directory: "components/virtual-input", Commit: commit, Rating: "G", License: "MIT",
			Title: "觸控與鍵鼠輸入", Summary: "一套動作表同時驅動手機虛擬搖桿動作鍵、電腦鍵鼠提示卡與改鍵設定，五語內建。",
			Keywords: []string{"手機搖桿", "虛擬搖桿", "搖桿", "觸控", "動作鍵", "左右滑卡", "改鍵", "joystick", "touch", "swipe"},
		},
		{
			ID: "community/ai-player-roster", Version: "1.0.1", Source: "github:hearthroom/components-community",
			Directory: "components/ai-player-roster", Commit: commit, Rating: "G", License: "MIT",
			Title: "AI 玩家席位大廳", Summary: "開局前讓玩家安排座位、增減 AI、開純觀戰，並為每位 AI 挑選模型與風格，五語內建。",
			Keywords: []string{"AI席位", "多人AI", "觀戰", "開局大廳", "選模型", "狼人殺", "桌遊", "拍賣", "lobby", "roster"},
		},
		{
			ID: "community/game-barrier", Version: "1.1.4", Source: "github:hearthroom/components-community",
			Directory: "components/game-barrier", Commit: commit, Rating: "G", License: "MIT",
			Title: "全頁遊戲返回與提示", Summary: "全頁遊戲的返回鍵、「回到遊戲」入口和出錯還原提示，裝上就有，五語內建。",
			Keywords: []string{"返回對話", "退出遊戲", "回到遊戲", "存檔遺失", "還原提示", "barrier", "return"},
		},
		{
			ID: "community/game-hud-kit", Version: "1.0.2", Source: "github:hearthroom/components-community",
			Directory: "components/game-hud-kit", Commit: commit, Rating: "G", License: "MIT",
			Title: "遊戲頂欄與組件抽屜", Summary: "遊戲頂欄、階段橫幅、輕量引導條與組件抽屜一次備齊，五語內建。",
			Keywords: []string{"頂欄", "遊戲頂欄", "階段橫幅", "引導條", "組件抽屜", "HUD", "header", "banner"},
		},
		{
			ID: "community/template-port", Version: "1.0.3", Source: "github:hearthroom/components-community",
			Directory: "components/template-port", Commit: commit, Rating: "G", License: "MIT",
			Title: "港口小遊戲範本", Summary: "開船賣貨的完整小遊戲，示範規則、存檔與 AI 決定天氣，適合當第一張遊戲卡的起點。",
			Keywords: []string{"港口", "小遊戲範本", "入門", "範本", "示範", "starter", "template"},
		},
		{
			ID: "community/adv-kit", Version: "1.0.0", Source: "github:hearthroom/components-community",
			Directory: "components/adv-kit", Commit: commit, Rating: "G", License: "MIT",
			Title: "視覺小說劇情套件", Summary: "視覺小說卡的轉場、立繪眨眼說話、場景配樂、圖鑑解鎖與多格存檔回溯零件，一套配齊。",
			Keywords: []string{"視覺小說", "AVG", "立繪", "眨眼", "轉場", "CG圖鑑", "回溯", "戀愛", "visual novel"},
		},
		{
			ID: "community/map-render", Version: "1.0.0", Source: "github:hearthroom/components-community",
			Directory: "components/map-render", Commit: commit, Rating: "G", License: "MIT",
			Title: "互動地區地圖", Summary: "在畫布上畫可拖曳、縮放與點選的地區地圖，支援分塊底圖、群組外框和自動標籤排版。",
			Keywords: []string{"地區地圖", "世界地圖", "策略地圖", "可拖曳", "縮放", "點選區域", "region map", "world map"},
		},
	}
}

func TestColloquialAuthorWishSearchTenCases(t *testing.T) {
	entries := fixtureCatalogEntries()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/components" {
			_ = json.NewEncoder(w).Encode(component.CatalogPage{Items: entries, Limit: 100})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	catalog := component.Catalog{
		Site:   api.New(srv.URL, srv.URL, "test", nil),
		GitHub: component.GitHub{HTTP: srv.Client()},
	}

	cases := []struct {
		wish       string
		wantComp   string
		wantRecipe string
	}{
		{"打到怪要有震動", "official/engine-phaser", "neon-survivor"},
		{"海龜湯", "official/game-core", "turtle-soup"},
		{"狼人殺", "community/ai-player-roster", "werewolf-table"},
		{"手機搖桿", "community/virtual-input", ""},
		{"像王權那樣左右滑卡管避難所資源", "community/virtual-input", "doomsday-reigns"},
		{"做個3D黑市拍賣桌讓四個AI互抬價", "official/engine-three", "black-market-auction"},
		{"視覺小說要有立繪眨眼跟CG圖鑑回溯", "community/adv-kit", "visual-novel"},
		{"可拖曳縮放點選領地的大戰略世界地圖", "community/map-render", "region-map"},
		{"我要做請出示證件那種海關嘴砲說服遊戲", "official/game-core", "customs-persuasion"},
		{"开局选AI模型和纯观战大厅", "community/ai-player-roster", ""},
	}

	hits := 0
	for _, tc := range cases {
		page, err := catalog.Search(context.Background(), url.Values{"q": {tc.wish}, "limit": {"10"}})
		if err != nil {
			t.Fatalf("%q: %v", tc.wish, err)
		}
		compHit := false
		for _, item := range page.Items {
			if item.ID == tc.wantComp {
				compHit = true
				break
			}
		}
		recipeHit := tc.wantRecipe == ""
		for _, rec := range page.Recipes {
			if rec.ID == tc.wantRecipe {
				recipeHit = true
				break
			}
		}
		if compHit && recipeHit {
			hits++
		} else {
			t.Errorf("wish %q missed: compHit=%v (want %s, got %v), recipeHit=%v (want %s, got %v)",
				tc.wish, compHit, tc.wantComp, page.Items, recipeHit, tc.wantRecipe, page.Recipes)
		}
	}
	if hits < 8 {
		t.Fatalf("only %d/10 wishes hit; need >= 8", hits)
	}
}

func TestGuideLoadsLiveAgentsMdWithoutDuplicating(t *testing.T) {
	entries := fixtureCatalogEntries()
	sourceDir := t.TempDir()
	mustWrite := func(rel, body string) {
		t.Helper()
		full := filepath.Join(sourceDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("components/game-core/AGENTS.md", "# Game core live guide\n\n    createGame(def, sdk)\n")
	mustWrite("components/ai-player-roster/AGENTS.md", "# AI player lobby live guide\n\n    createRoster({ sdk })\n")
	mustWrite("components/virtual-input/AGENTS.md", "# Touch controls live guide\n\n    createVirtualInput({ container })\n")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/components" {
			_ = json.NewEncoder(w).Encode(component.CatalogPage{Items: entries, Limit: 100})
			return
		}
		if r.URL.Path == "/v1/components/community/virtual-input" {
			_ = json.NewEncoder(w).Encode(component.CatalogDetail{CatalogEntry: entries[3]})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	catalog := component.Catalog{
		Site:   api.New(srv.URL, srv.URL, "test", nil),
		GitHub: component.GitHub{HTTP: srv.Client()},
	}

	// 1. Recipe guide by idea ("狼人殺")
	guide, err := catalog.BuildGuide(context.Background(), "狼人殺", component.GuideOptions{SourceDir: sourceDir})
	if err != nil {
		t.Fatal(err)
	}
	if guide.Recipe == nil || guide.Recipe.ID != "werewolf-table" {
		t.Fatalf("expected werewolf-table recipe, got %+v", guide.Recipe)
	}
	if len(guide.Ready) == 0 || len(guide.Planned) == 0 {
		t.Fatalf("expected both ready and planned components, got ready=%d planned=%d", len(guide.Ready), len(guide.Planned))
	}
	foundLive := false
	for _, g := range guide.Ready {
		if g.ID == "community/ai-player-roster" && strings.Contains(g.AgentGuide, "createRoster({ sdk })") {
			foundLive = true
		}
	}
	if !foundLive {
		t.Fatalf("expected live AGENTS.md content for ai-player-roster, got %+v", guide.Ready)
	}

	// 2. Single component guide by ID
	compGuide, err := catalog.BuildGuide(context.Background(), "community/virtual-input", component.GuideOptions{SourceDir: sourceDir})
	if err != nil {
		t.Fatal(err)
	}
	if len(compGuide.Ready) != 1 || !strings.Contains(compGuide.Ready[0].AgentGuide, "createVirtualInput") {
		t.Fatalf("expected live AGENTS.md for community/virtual-input, got %+v", compGuide.Ready)
	}
}

func TestCodeReviewRegressions(t *testing.T) {
	entries := fixtureCatalogEntries()
	var seenVersionQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/components":
			_ = json.NewEncoder(w).Encode(component.CatalogPage{Items: entries, Limit: 100})
		case "/v1/components/community/virtual-input":
			seenVersionQuery = r.URL.Query().Get("version")
			_ = json.NewEncoder(w).Encode(component.CatalogDetail{CatalogEntry: entries[3]})
		case "/v1/components/official/evil":
			_ = json.NewEncoder(w).Encode(component.CatalogDetail{
				CatalogEntry: component.CatalogEntry{
					ID: "official/evil", Version: "1.0.0", Source: "github:hearthroom/components",
					Directory: "components/evil", Commit: strings.Repeat("a", 40),
					Manifest: json.RawMessage(`{"agentGuide":"../secret.md"}`),
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	catalog := component.Catalog{
		Site:   api.New(srv.URL, srv.URL, "test", nil),
		GitHub: component.GitHub{HTTP: srv.Client()},
	}

	// Finding 1: traversal in agentGuide is rejected.
	if _, err := catalog.BuildGuide(context.Background(), "official/evil", component.GuideOptions{SourceDir: t.TempDir()}); err == nil || !strings.Contains(err.Error(), "invalid agentGuide path") {
		t.Fatalf("expected traversal rejection, got %v", err)
	}

	// Finding 2: planned component names fall back to recipes instead of 404; @version is forwarded.
	for _, planned := range []string{"collection", "ai-judge", "community/ai-judge"} {
		g, err := catalog.BuildGuide(context.Background(), planned, component.GuideOptions{Offline: true})
		if err != nil {
			t.Fatalf("planned component %q failed: %v", planned, err)
		}
		if g.Recipe == nil {
			t.Fatalf("planned component %q should fall back to a recipe", planned)
		}
	}
	if _, err := catalog.BuildGuide(context.Background(), "community/virtual-input@1.0.1", component.GuideOptions{}); err != nil {
		t.Fatal(err)
	}
	if seenVersionQuery != "1.0.1" {
		t.Fatalf("expected version=1.0.1 forwarded to catalog, got %q", seenVersionQuery)
	}

	// Finding 3: English plurals/prefixes match keywords while short ASCII tokens keep boundaries.
	for _, q := range []string{"joysticks", "saves", "templates"} {
		page, err := catalog.Search(context.Background(), url.Values{"q": {q}, "limit": {"5"}})
		if err != nil || len(page.Items) == 0 {
			t.Fatalf("expected hits for English query %q, got %v (err=%v)", q, page.Items, err)
		}
	}

	// Finding 4: offset pagination slices ranked results; --source community filters recipes by community membership.
	p1, err := catalog.Search(context.Background(), url.Values{"q": {"狼人殺"}, "limit": {"2"}, "offset": {"0"}})
	if err != nil || len(p1.Items) != 2 || !p1.HasNext {
		t.Fatalf("page 1 unexpected: %+v err=%v", p1, err)
	}
	p2, err := catalog.Search(context.Background(), url.Values{"q": {"狼人殺"}, "limit": {"2"}, "offset": {"2"}})
	if err != nil || len(p2.Items) == 0 || p2.Items[0].ID == p1.Items[0].ID {
		t.Fatalf("page 2 should continue ranked slice without duplicate: p1=%v p2=%v err=%v", p1.Items, p2.Items, err)
	}
	comm, err := catalog.Search(context.Background(), url.Values{"q": {"狼人殺"}, "source": {"community"}, "limit": {"5"}})
	if err != nil || len(comm.Recipes) == 0 || comm.Recipes[0].ID != "werewolf-table" {
		t.Fatalf("community source should return matching community recipes: %+v err=%v", comm.Recipes, err)
	}

	// Finding 5: Simplified Chinese 桌游 / 2D游戏 fold properly.
	for _, tc := range []struct{ q, want string }{
		{"桌游", "community/ai-player-roster"},
		{"2D游戏", "official/engine-phaser"},
	} {
		page, err := catalog.Search(context.Background(), url.Values{"q": {tc.q}, "limit": {"5"}})
		if err != nil || len(page.Items) == 0 || page.Items[0].ID != tc.want {
			t.Fatalf("Simplified query %q: want top %s, got %+v (err=%v)", tc.q, tc.want, page.Items, err)
		}
	}
}
