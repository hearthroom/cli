package preview

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

func makeMinimalPreviewCard(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	rules := `{"pageMode":"sandbox","rules":[{"id":"game-launch","enabled":true,"replace":"<script type=\"module\">window.__BOOTED__=true;</script>"}]}`
	if err := os.WriteFile(filepath.Join(dir, "rules.json"), []byte(rules), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "card.json"), []byte(`{"name":"Test Card","language":"zh-Hant"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestSinglePlayerPreviewUnchanged(t *testing.T) {
	cardDir := makeMinimalPreviewCard(t)
	opts := GameOptions{Locale: "zh-Hant", Theme: "dark", Mode: "normal"}
	doc, err := RenderGamePreviewHTML(cardDir, opts)
	if err != nil {
		t.Fatalf("RenderGamePreviewHTML: %v", err)
	}
	if strings.Contains(doc, "room-bridge.js") {
		t.Fatalf("single-player HTML must not include room-bridge.js")
	}
	if strings.Contains(doc, `"multiplayer"`) {
		t.Fatalf("single-player config must not include multiplayer key")
	}

	h := GameHandler(cardDir, opts)
	for _, path := range []string{
		"/__hr_preview/multiplayer",
		"/__hr_preview/room-hub.mjs",
		"/__hr_preview/room-worker.mjs",
		"/__hr_preview/room-bridge.js",
		"/__hr_preview/room-local.mjs",
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("single-player preview %s returned %d, want 404", path, rec.Code)
		}
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/__hr_preview/game-sdk.js", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("single-player game-sdk.js returned %d, want 200", rec.Code)
	}
}

func TestMultiplayerPreviewRoutesAndControls(t *testing.T) {
	cardDir := makeMinimalPreviewCard(t)
	opts := GameOptions{
		Locale:  "zh-Hant",
		Theme:   "dark",
		Mode:    "normal",
		Players: 6,
	}
	doc, err := RenderGamePreviewHTML(cardDir, opts)
	if err != nil {
		t.Fatalf("RenderGamePreviewHTML(multiplayer): %v", err)
	}
	sdkIdx := strings.Index(doc, `<script src="/__hr_preview/game-sdk.js"></script>`)
	bridgeIdx := strings.Index(doc, `<script src="/__hr_preview/room-bridge.js"></script>`)
	modIdx := strings.Index(doc, `<script type="module">`)
	if sdkIdx < 0 || bridgeIdx < 0 || modIdx < 0 || !(sdkIdx < bridgeIdx && bridgeIdx < modIdx) {
		t.Fatalf("expected script order game-sdk.js < room-bridge.js < module, got %d %d %d", sdkIdx, bridgeIdx, modIdx)
	}
	if !strings.Contains(doc, `"multiplayer":{"players":6,"workerUrl":"/__hr_preview/room-worker.mjs"}`) {
		t.Fatalf("expected multiplayer config in preview HTML")
	}

	h := GameHandler(cardDir, opts)
	checks := []struct {
		path        string
		contentType string
		mustContain []string
		mustNotHave []string
	}{
		{
			path:        "/__hr_preview/multiplayer",
			contentType: "text/html",
			mustContain: []string{"本機預覽是模擬，不含積分與重來次數、發言頻率與內容規則、切到背景與卡片下架，這些請用私人試玩卡測", "同頁並排", "快轉 +5s", "沒有人支付", "支付者積分不足", "模擬下次 AI 失敗", "暫停 AI", "恢復 AI", "結束房間", "模擬文字被擋", "開發工具：檢視每位玩家實際收到的資料"},
			mustNotHave: []string{"點數"},
		},
		{
			path:        "/__hr_preview/room-hub.mjs",
			contentType: "text/javascript",
			mustContain: []string{"createRoomHub", "passLead", "aiStatus", "aiFailNext", "aiPauseIdle", "aiResume", "endRoom", "textRefuse"},
		},
		{
			path:        "/__hr_preview/room-worker.mjs",
			contentType: "text/javascript",
			mustContain: []string{"/__hr_preview/room-local.mjs", "/__hr_preview/room-hub.mjs"},
		},
		{
			path:        "/__hr_preview/room-bridge.js",
			contentType: "text/javascript",
			mustContain: []string{"__HR_GAME_PREVIEW_ATTACH_ROOM__", "SharedWorker", "spectator"},
			mustNotHave: []string{"BroadcastChannel"},
		},
		{
			path:        "/__hr_preview/room-local.mjs",
			contentType: "text/javascript",
			mustContain: []string{"createLocalRooms"},
		},
	}
	for _, tc := range checks {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s returned %d, want 200", tc.path, rec.Code)
		}
		if !strings.Contains(rec.Header().Get("Content-Type"), tc.contentType) {
			t.Fatalf("GET %s Content-Type = %q, want %q", tc.path, rec.Header().Get("Content-Type"), tc.contentType)
		}
		body := rec.Body.String()
		for _, want := range tc.mustContain {
			if !strings.Contains(body, want) {
				t.Fatalf("GET %s missing %q", tc.path, want)
			}
		}
		for _, bad := range tc.mustNotHave {
			if strings.Contains(body, bad) {
				t.Fatalf("GET %s should not contain %q", tc.path, bad)
			}
		}
	}
}

func TestMultiplayerPreviewHubAndBridge(t *testing.T) {
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed; skipping JS multiplayer hub tests")
	}
	cmd := exec.Command(nodeBin, "--test", "multiplayer_preview_test.mjs")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("multiplayer_preview_test.mjs failed: %v\n%s", err, string(out))
	}
}

func TestMultiplayerPreviewInChrome(t *testing.T) {
	chrome, err := FindChrome()
	if err != nil {
		t.Skip("no local Chrome found:", err)
	}
	cardDir := makeMinimalPreviewCard(t)
	srv := httptest.NewServer(GameHandler(cardDir, GameOptions{Locale: "zh-Hant", Theme: "dark", Mode: "normal", Players: 4}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	allocCtx, cancelAlloc := gameAllocator(ctx, chrome)
	defer cancelAlloc()

	// Control tab (hosts SharedWorker connection for timer advance)
	ctlCtx, cancelCtl := chromedp.NewContext(allocCtx)
	defer cancelCtl()
	if err := chromedp.Do(ctlCtx, chromedp.Navigate(srv.URL+"/__hr_preview/multiplayer?players=4")); err != nil {
		t.Fatalf("open multiplayer control page: %v", err)
	}
	if err := waitFor(ctlCtx, `!!document.getElementById('btn-reset')`, 10*time.Second); err != nil {
		t.Fatalf("control page did not mount: %v", err)
	}

	// Tab P1: creates room
	p1Ctx, cancelP1 := chromedp.NewContext(ctlCtx)
	defer cancelP1()
	if err := chromedp.Do(p1Ctx, chromedp.Navigate(srv.URL+"/?player=1&name=Alice")); err != nil {
		t.Fatalf("open P1 tab: %v", err)
	}
	if err := waitFor(p1Ctx, `!!window.sdk && window.sdk.capabilities().rooms === true`, 10*time.Second); err != nil {
		t.Fatalf("P1 bridge did not attach: %v", err)
	}
	code, err := chromedp.Run(p1Ctx, chromedp.Evaluate[string](
		`(async () => (await window.sdk.room.create({ capacity: 4, spectators: 4, presence: 'everyone' })).code)()`,
		chromedp.EvalAwaitPromise,
	))
	if err != nil || code == "" {
		t.Fatalf("P1 create room failed: code=%q err=%v", code, err)
	}

	// Tab P2: joins room, then reloads (must see pending()==='rejoin' and rejoin via join()), then second tab replaces first
	p2Ctx, cancelP2 := chromedp.NewContext(ctlCtx)
	defer cancelP2()
	if err := chromedp.Do(p2Ctx, chromedp.Navigate(srv.URL+"/?player=2&name=Bob&room="+code)); err != nil {
		t.Fatalf("open P2 tab: %v", err)
	}
	if err := waitFor(p2Ctx, `!!window.sdk && window.sdk.capabilities().rooms === true`, 10*time.Second); err != nil {
		t.Fatalf("P2 bridge did not attach: %v", err)
	}
	p2Joined, err := chromedp.Run(p2Ctx, chromedp.Evaluate[int](
		`(async () => { await window.sdk.room.join(); return window.sdk.room.members().length; })()`,
		chromedp.EvalAwaitPromise,
	))
	if err != nil || p2Joined != 2 {
		t.Fatalf("P2 join room failed: members=%d err=%v", p2Joined, err)
	}

	// Reload P2 tab: must NOT auto-attach as online; pending() must be 'rejoin' until card calls join()
	if err := chromedp.Do(p2Ctx, chromedp.Reload()); err != nil {
		t.Fatalf("reload P2 tab: %v", err)
	}
	if err := waitFor(p2Ctx, `!!window.sdk && window.sdk.room.pending() === 'rejoin'`, 10*time.Second); err != nil {
		t.Fatalf("reloaded P2 tab did not report pending()==='rejoin': %v", err)
	}
	type reloadState struct {
		Pending    string `json:"pending"`
		InRoom     bool   `json:"inRoom"`
		Connection string `json:"connection"`
	}
	reloaded, err := chromedp.Run(p2Ctx, chromedp.Evaluate[reloadState](`({
		pending: String(window.sdk.room.pending()),
		inRoom: window.sdk.room.info() !== null,
		connection: window.sdk.room.connection(),
	})`))
	if err != nil || reloaded.Pending != "rejoin" || reloaded.InRoom || reloaded.Connection != "closed" {
		t.Fatalf("unexpected P2 state after reload: %+v err=%v", reloaded, err)
	}
	if _, err := chromedp.Run(p2Ctx, chromedp.Evaluate[string](
		`(async () => { await window.sdk.room.join(); return window.sdk.room.connection(); })()`,
		chromedp.EvalAwaitPromise,
	)); err != nil {
		t.Fatalf("P2 rejoin after reload failed: %v", err)
	}

	// Open second tab for P2 while first P2 tab is open: second tab join() must replace first P2 tab
	p2SecondCtx, cancelP2Second := chromedp.NewContext(ctlCtx)
	defer cancelP2Second()
	if err := chromedp.Do(p2SecondCtx, chromedp.Navigate(srv.URL+"/?player=2&name=Bob&room="+code)); err != nil {
		t.Fatalf("open P2 second tab: %v", err)
	}
	if err := waitFor(p2SecondCtx, `!!window.sdk && window.sdk.room.pending() === 'rejoin'`, 10*time.Second); err != nil {
		t.Fatalf("P2 second tab did not report pending()==='rejoin': %v", err)
	}
	if _, err := chromedp.Run(p2SecondCtx, chromedp.Evaluate[string](
		`(async () => { await window.sdk.room.join(); return window.sdk.room.connection(); })()`,
		chromedp.EvalAwaitPromise,
	)); err != nil {
		t.Fatalf("P2 second tab join failed: %v", err)
	}
	if err := waitFor(p2Ctx, `window.sdk.room.connection() === 'replaced'`, 5*time.Second); err != nil {
		t.Fatalf("old P2 tab did not transition to replaced: %v", err)
	}
	// Close the replaced first P2 tab and keep p2SecondCtx as the active P2 tab for the handover check below
	if err := chromedp.Do(p2Ctx, chromedp.Navigate("about:blank")); err != nil {
		t.Fatalf("close replaced P2 tab: %v", err)
	}
	cancelP2()
	p2Ctx = p2SecondCtx

	// Tab Spec: joins with ?spectator=1 and appears as spectator
	specCtx, cancelSpec := chromedp.NewContext(ctlCtx)
	defer cancelSpec()
	if err := chromedp.Do(specCtx, chromedp.Navigate(srv.URL+"/?player=101&name=Spec101&room="+code+"&spectator=1")); err != nil {
		t.Fatalf("open spectator tab: %v", err)
	}
	if err := waitFor(specCtx, `!!window.sdk && window.sdk.capabilities().rooms === true`, 10*time.Second); err != nil {
		t.Fatalf("spectator bridge did not attach: %v", err)
	}
	specFlag, err := chromedp.Run(specCtx, chromedp.Evaluate[bool](
		`(async () => { await window.sdk.room.join(); const me = window.sdk.room.info().self; return window.sdk.room.members().find((m) => m.id === me)?.spectator === true; })()`,
		chromedp.EvalAwaitPromise,
	))
	if err != nil || !specFlag {
		t.Fatalf("spectator join failed: spectator=%v err=%v", specFlag, err)
	}

	// Close P1 tab (navigating away triggers pagehide/beforeunload -> player:bye -> disconnect)
	if err := chromedp.Do(p1Ctx, chromedp.Navigate("about:blank")); err != nil {
		t.Fatalf("close P1 tab: %v", err)
	}
	cancelP1()
	time.Sleep(150 * time.Millisecond)

	// Advance clock via control page (+10m button) -> P1 becomes offline, lead & host hand over to P2
	if _, err := chromedp.Run(ctlCtx, chromedp.Evaluate[bool](`(() => { const b = document.querySelector('button[data-adv="600000"]'); if (!b) return false; b.click(); return true; })()`)); err != nil {
		t.Fatalf("advance clock on control page: %v", err)
	}

	// The bridge can deliver room:lead before the room:change that transfers host.
	const p2Snapshot = `(() => {
		const info = window.sdk.room.info();
		const p1 = window.sdk.room.members().find((m) => m.name === 'Alice');
		return {
			p1Presence: p1 ? String(p1.presence) : 'missing',
			p2IsLead: window.sdk.room.lead.get().self === true,
			p2IsHost: info.host === info.self,
		};
	})()`
	const handoverReady = `(({p1Presence, p2IsLead, p2IsHost}) =>
		p1Presence === 'offline' && p2IsLead && p2IsHost)(` + p2Snapshot + `)`
	waitErr := waitFor(p2Ctx, handoverReady, 5*time.Second)

	type p2State struct {
		P1Presence string `json:"p1Presence"`
		P2IsLead   bool   `json:"p2IsLead"`
		P2IsHost   bool   `json:"p2IsHost"`
	}
	after, err := chromedp.Run(p2Ctx, chromedp.Evaluate[p2State](p2Snapshot))
	if err != nil {
		t.Fatalf("inspect P2 after P1 closed tab: %v", err)
	}
	if waitErr != nil {
		t.Fatalf("P1 disconnect and P2 handover did not complete: %v; got %+v", waitErr, after)
	}
	if after.P1Presence != "offline" || !after.P2IsLead || !after.P2IsHost {
		t.Fatalf("expected P1 offline and P2 lead+host after closing P1 tab and advancing clock, got %+v", after)
	}
}
