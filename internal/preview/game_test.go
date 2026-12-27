package preview

import (
	"context"
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

func writeGameFixture(t *testing.T, launchBody string, extraAssets map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	mustWrite := func(rel, content string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("card.json", `{
  "formatVersion": 1,
  "name": "Test Pier",
  "language": "zh-Hant",
  "game": { "engine": "dom", "tags": [19] },
  "tools": [
    {
      "name": "weather",
      "description": "Set weather",
      "schema": {
        "type": "object",
        "required": ["kind", "line"],
        "properties": {
          "kind": { "type": "string", "enum": ["calm", "fog", "storm"] },
          "line": { "type": "string", "minLength": 2 }
        }
      }
    }
  ]
}`)
	mustWrite("assets/mod.mjs", `export const greeting = "hello-from-local-gh";`)
	for rel, body := range extraAssets {
		mustWrite("assets/"+rel, body)
	}
	mustWrite("assets/manifest.json", `{
  "version": 1,
  "assets": {
    "mod": { "path": "mod.mjs", "bytes": 42, "sha256": "`+strings.Repeat("a", 64)+`", "group": "boot", "kind": "script", "aiGenerated": false }
  }
}`)
	ruleJSON, err := json.Marshal(map[string]any{
		"pageMode":   "sandbox",
		"cardFormat": "tavern",
		"rules": []map[string]any{
			{
				"id":      "game-launch",
				"name":    "Launch",
				"find":    "⟦hearthroom-game-launch⟧",
				"replace": "<script type=\"module\">\n" + launchBody + "\n</script>",
				"enabled": true,
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	mustWrite("rules.json", string(ruleJSON))
	return dir
}

func TestRenderGamePreviewHTMLInjectsLocalManifestAndServesAssets(t *testing.T) {
	dir := writeGameFixture(t, `const MANIFEST = /*hr:manifest*/{"version":1,"assets":{}}/*/hr:manifest*/; console.log(MANIFEST);`, nil)
	htmlDoc, err := RenderGamePreviewHTML(dir, GameOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(htmlDoc, `"/gh/mod.mjs"`) {
		t.Fatalf("expected rewritten /gh/mod.mjs manifest URL in rendered HTML:\n%s", htmlDoc)
	}
	if !strings.Contains(htmlDoc, `<script src="/__hr_preview/game-sdk.js"></script>`) {
		t.Fatalf("expected synthetic SDK script tag in rendered HTML")
	}

	h := GameHandler(dir, GameOptions{})
	// Valid asset under /gh/
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/gh/mod.mjs", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /gh/mod.mjs = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/javascript") {
		t.Fatalf("Content-Type = %q, want text/javascript", ct)
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("expected CORS * header on /gh/ assets")
	}
	// Path traversal blocked directly on asset handler and via percent-encoding
	ah := gameAssetsHandler(filepath.Join(dir, "assets"))
	rec2 := httptest.NewRecorder()
	ah.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/../card.json", nil))
	if rec2.Code != http.StatusNotFound {
		t.Fatalf("asset handler /../card.json = %d, want 404", rec2.Code)
	}
	rec3 := httptest.NewRecorder()
	h.ServeHTTP(rec3, httptest.NewRequest(http.MethodGet, "/gh/%2e%2e/card.json", nil))
	if rec3.Code != http.StatusNotFound && rec3.Code != http.StatusMovedPermanently && rec3.Code != http.StatusTemporaryRedirect {
		t.Fatalf("GET /gh/%%2e%%2e/card.json = %d, want 404 or safe redirect", rec3.Code)
	}
	if strings.Contains(rec3.Body.String(), "Test Pier") {
		t.Fatalf("path traversal leaked card.json")
	}

	// Private card files must never be exposed over /card/
	if err := os.WriteFile(filepath.Join(dir, "definition.md"), []byte("secret-author-prompt"), 0o644); err != nil {
		t.Fatal(err)
	}
	recCard := httptest.NewRecorder()
	h.ServeHTTP(recCard, httptest.NewRequest(http.MethodGet, "/card/definition.md", nil))
	if recCard.Code != http.StatusNotFound {
		t.Fatalf("GET /card/definition.md = %d, want 404 (must not expose private card files)", recCard.Code)
	}

	// Query lang parameter must be HTML-attribute escaped (no reflected XSS)
	recXSS := httptest.NewRecorder()
	h.ServeHTTP(recXSS, httptest.NewRequest(http.MethodGet, `/?lang=%22%3E%3Cscript%3Ealert(1)%3C/script%3E`, nil))
	if recXSS.Code != http.StatusOK {
		t.Fatalf("GET /?lang=... = %d", recXSS.Code)
	}
	if strings.Contains(recXSS.Body.String(), `"><script>alert(1)`) {
		t.Fatalf("reflected XSS via lang attribute:\n%s", recXSS.Body.String())
	}

	// Backtick fences inside <script> string literals must not be stripped, while Markdown fences outside scripts are ignored.
	fenceDir := writeGameFixture(t, "const md = \"```js\\nkeep\\n```\"; console.log(md);", nil)
	fenceHTML, err := RenderGamePreviewHTML(fenceDir, GameOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fenceHTML, "keep") {
		t.Fatalf("inline script containing triple backticks was stripped:\n%s", fenceHTML)
	}
}

func TestParseGameSizesAndPlanGameShots(t *testing.T) {
	sizes, err := ParseGameSizes("")
	if err != nil {
		t.Fatal(err)
	}
	if len(sizes) != 2 || sizes[0].W != 390 || sizes[0].H != 844 || sizes[1].W != 1440 || sizes[1].H != 900 {
		t.Fatalf("default sizes = %+v, want 390x844 and 1440x900", sizes)
	}
	shots, err := PlanGameShots(sizes, "dark")
	if err != nil {
		t.Fatal(err)
	}
	if len(shots) != 2 || shots[0].Name != "phone" || shots[1].Name != "desktop" {
		t.Fatalf("dark shots = %+v", shots)
	}
	both, err := PlanGameShots(sizes, "both")
	if err != nil {
		t.Fatal(err)
	}
	if len(both) != 4 || both[0].Name != "phone-dark" || both[1].Name != "phone-light" {
		t.Fatalf("both shots = %+v", both)
	}
}

func TestGameSDKContractBehaviorsInChrome(t *testing.T) {
	chrome, err := FindChrome()
	if err != nil {
		t.Skip("no local Chrome found:", err)
	}
	dir := writeGameFixture(t, `
const MANIFEST = /*hr:manifest*/{"version":1,"assets":{}}/*/hr:manifest*/;
const sdk = window.sdk;
sdk.stage.open('full');
const root = document.createElement('div');
root.id = 'app';
root.textContent = 'ready';
sdk.stage.el().append(root);
import(new URL(MANIFEST.assets.mod.url, location.origin).href).then((m) => {
  window.__modGreeting = m.greeting;
});
`, nil)

	// The launch module can run after the SDK's initial reset on a busy runner.
	// Observe the real SDK in the same JS task that starts its timer, before
	// any timer callback can run, even with the shortest history delay.
	handler := GameHandler(dir, GameOptions{HistoryReadyMs: 1, ArchiveDelayMs: 60, SwitchResetDelayMs: 25})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(w, r)
		if r.URL.Path == "/__hr_preview/game-sdk.js" {
			_, _ = w.Write([]byte(`
window.__initialHistoryCaps = window.sdk.history.capabilities();
window.__historyEvents = [];
window.sdk.history.onChange((ev) => window.__historyEvents.push(ev));
`))
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	allocCtx, cancelAlloc := gameAllocator(ctx, chrome)
	defer cancelAlloc()
	tabCtx, cancelTab := chromedp.NewContext(allocCtx)
	defer cancelTab()

	if err := chromedp.Do(tabCtx, chromedp.Navigate(srv.URL+"/")); err != nil {
		t.Fatal(err)
	}
	if err := waitFor(tabCtx, `window.__modGreeting === "hello-from-local-gh" && window.__hrGamePreview.getFacts().historyAvailable === true`, 10*time.Second); err != nil {
		t.Fatal(err)
	}

	type contractResult struct {
		InitialAvail         bool     `json:"initialAvail"`
		InitialReason        string   `json:"initialReason"`
		InitialResetCount    int      `json:"initialResetCount"`
		SaveID               string   `json:"saveId"`
		SaveCurrent          string   `json:"saveCurrent"`
		EventsAfterSave      []string `json:"eventsAfterSave"`
		StageVisibleAfterSw  bool     `json:"stageVisibleAfterSw"`
		SwitchResetRevs      []string `json:"switchResetRevs"`
		RenameKeptStageOpen  bool     `json:"renameKeptStageOpen"`
		RenameDidNotSwitch   bool     `json:"renameDidNotSwitch"`
		BusyCode             string   `json:"busyCode"`
		RateLimitCode        string   `json:"rateLimitCode"`
		MockToolKind         string   `json:"mockToolKind"`
		MockCharged          int      `json:"mockCharged"`
		MockCallID           string   `json:"mockCallId"`
		ContextListRoles     []string `json:"contextListRoles"`
		ModelsCount          int      `json:"modelsCount"`
		DotSaveKeyCode       string   `json:"dotSaveKeyCode"`
		DefaultStageMode     string   `json:"defaultStageMode"`
		RateWindowCountAfter int      `json:"rateWindowCountAfter"`
		MessageReplyToOK     bool     `json:"messageReplyToOk"`
	}
	script := `(async () => {
  const sdk = window.sdk;
  const initCaps = window.__initialHistoryCaps;
  const initResets = window.__historyEvents.filter(ev => ev.kind === 'reset' && ev.revision != null).length;

  // 1. archive.save switches conversation, closes stage before conversation:switch, emits two resets
  const order = [];
  sdk.on('stage:close', () => order.push('stage:close'));
  sdk.on('conversation:switch', () => order.push('conversation:switch'));
  const switchResets = [];
  sdk.history.onChange((ev) => {
    if (ev.kind === 'reset') switchResets.push(ev.revision === null ? 'null' : ev.revision);
  });
  const saved = await sdk.archive.save('slot-1');
  const stageVisibleAfterSw = sdk.stage.visible();
  await new Promise((r) => setTimeout(r, 80));

  // 2. rename does NOT close stage or switch conversation; stage.open() with no arg defaults to 'content'
  sdk.stage.open();
  const defaultStageMode = document.getElementById('stage').getAttribute('data-stage') || '';
  const beforeRenameOrder = order.length;
  await sdk.archive.rename(saved.id, 'renamed-slot');
  const renameKeptStageOpen = sdk.stage.visible();
  const renameDidNotSwitch = order.length === beforeRenameOrder;

  // 3. Concurrent archive call returns BUSY AND counts toward 10/min rate limit.
  // RATE_LIMITED rejections must NOT push into the window.
  let busyCode = '';
  let rateLimitCode = '';
  const active = sdk.archive.rename(saved.id, 'r-3'); // write #3 (in flight for 60ms)
  for (let i = 4; i <= 10; i++) {
    try { await sdk.archive.rename(saved.id, 'r-' + i); }
    catch (e) { if (!busyCode) busyCode = e.code || ''; }
  }
  try { await sdk.archive.rename(saved.id, 'r-11'); }
  catch (e) { rateLimitCode = e.code || ''; }
  const rateWindowCountAfter = window.__hrGamePreview.getArchiveWriteCount();
  await active;

  // 4. save key pattern rejects dots (matching sandbox-contract.json ^[A-Za-z0-9_-]{1,64}$)
  let dotSaveKeyCode = '';
  try { await sdk.save.set('bad.key', 1); }
  catch (e) { dotSaveKeyCode = e.code || ''; }

  // 5. Local mock AI context.run returns callId, appends user + settled assistant entries at 0 credits
  const runRes = await sdk.context.run('dockmaster', { turn: 1 }, { tool: 'weather', idempotencyKey: 'op-1' });
  const listRes = await sdk.context.list('dockmaster', { afterSeq: 0, limit: 10 });
  const modelsRes = await sdk.context.models('dockmaster');

  // 6. sdk.message.send attaches replyTo pointing at the user message id
  let lastAiMsg = null;
  sdk.on('message:done', (m) => { lastAiMsg = m; });
  await sdk.message.send('hi', { tool: 'weather' });
  const hist = await sdk.history.list({ content: true });
  const userItem = hist.items.find((x) => x.role === 'user');
  const messageReplyToOk = !!(userItem && lastAiMsg && lastAiMsg.replyTo === userItem.id);

  return {
    initialAvail: !!initCaps.available,
    initialReason: String(initCaps.reason || ''),
    initialResetCount: initResets,
    saveId: saved.id,
    saveCurrent: saved.current,
    eventsAfterSave: order,
    stageVisibleAfterSw,
    switchResetRevs: switchResets,
    renameKeptStageOpen,
    renameDidNotSwitch,
    busyCode,
    rateLimitCode,
    mockToolKind: runRes.toolCall?.args?.kind || '',
    mockCharged: runRes.charged,
    mockCallId: runRes.callId || '',
    contextListRoles: listRes.entries.map((e) => e.role),
    modelsCount: modelsRes.models.length,
    dotSaveKeyCode,
    defaultStageMode,
    rateWindowCountAfter,
    messageReplyToOk,
  };
})()`
	got, err := chromedp.Run(tabCtx, chromedp.Evaluate[contractResult](script, chromedp.EvalAwaitPromise))
	if err != nil {
		t.Fatal(err)
	}
	if got.InitialAvail || got.InitialReason != "no_conversation" || got.InitialResetCount < 1 {
		t.Fatalf("initial history contract failed: %+v", got)
	}
	if got.SaveID == "" || got.SaveCurrent == "" || got.SaveID == got.SaveCurrent {
		t.Fatalf("archive.save return shape wrong: %+v", got)
	}
	if got.StageVisibleAfterSw {
		t.Fatalf("expected stage to be closed after archive.save switch")
	}
	if strings.Join(got.EventsAfterSave, ",") != "stage:close,conversation:switch" {
		t.Fatalf("eventsAfterSave = %v, want [stage:close conversation:switch]", got.EventsAfterSave)
	}
	if len(got.SwitchResetRevs) < 2 || got.SwitchResetRevs[0] != "null" || got.SwitchResetRevs[1] == "null" {
		t.Fatalf("switchResetRevs = %v, want [null, <revision>]", got.SwitchResetRevs)
	}
	if !got.RenameKeptStageOpen || !got.RenameDidNotSwitch {
		t.Fatalf("rename should not close stage or switch conversation: %+v", got)
	}
	if got.BusyCode != "BUSY" {
		t.Fatalf("concurrent archive call code = %q, want BUSY", got.BusyCode)
	}
	if got.RateLimitCode != "RATE_LIMITED" || got.RateWindowCountAfter != 10 {
		t.Fatalf("rate limit check failed (code=%q, windowCount=%d)", got.RateLimitCode, got.RateWindowCountAfter)
	}
	if got.DotSaveKeyCode != "INVALID_ARGS" {
		t.Fatalf("dotted save key code = %q, want INVALID_ARGS", got.DotSaveKeyCode)
	}
	if got.DefaultStageMode != "content" {
		t.Fatalf("default stage.open() mode = %q, want content", got.DefaultStageMode)
	}
	if got.MockToolKind != "calm" || got.MockCharged != 0 || got.MockCallID == "" || strings.Join(got.ContextListRoles, ",") != "user,assistant" || got.ModelsCount < 1 {
		t.Fatalf("mock AI context.run/list/models failed: %+v", got)
	}
	if !got.MessageReplyToOK {
		t.Fatalf("expected sdk.message.send AI message to include replyTo matching user id")
	}
}

func TestRunGamePreviewCapturesTwoShotsAndDetectsErrors(t *testing.T) {
	chrome, err := FindChrome()
	if err != nil {
		t.Skip("no local Chrome found:", err)
	}

	// Clean card: 0 errors, two PNGs of exact 390x844 and 1440x900 dimensions.
	cleanDir := writeGameFixture(t, `
const sdk = window.sdk;
sdk.stage.open('full');
const box = document.createElement('div');
box.style.cssText = 'width:100%;height:100%;display:grid;place-items:center;background:#123;color:#fff;font:24px sans-serif';
box.textContent = 'Clean Game';
sdk.stage.el().append(box);
`, nil)
	srv, err := ListenGame(cleanDir, 0, GameOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	outDir := filepath.Join(cleanDir, "preview", "game-shots")
	shots, err := PlanGameShots(DefaultGameSizes, "dark")
	if err != nil {
		t.Fatal(err)
	}
	results, err := RunGamePreview(context.Background(), GameDriveOptions{
		Chrome:      chrome,
		Origin:      srv.Origin,
		Locale:      "zh-Hant",
		Mode:        "normal",
		Shots:       shots,
		OutDir:      outDir,
		SettleDelay: 200 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	rep := BuildGamePreviewReport(cleanDir, outDir, "zh-Hant", "normal", results)
	if rep.ErrorCount != 0 || rep.Status != "ok" {
		t.Fatalf("expected 0 errors for clean card, got %+v", rep)
	}
	for i, want := range DefaultGameSizes {
		f, err := os.Open(filepath.Join(outDir, rep.Shots[i].Shot))
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := png.DecodeConfig(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Width != want.W || cfg.Height != want.H {
			t.Fatalf("%s PNG size = %dx%d, want %dx%d", rep.Shots[i].Shot, cfg.Width, cfg.Height, want.W, want.H)
		}
	}

	// Broken card: console.error + 404 asset fetch -> detected in Errors.
	badDir := writeGameFixture(t, `
const sdk = window.sdk;
sdk.stage.open('full');
const box = document.createElement('div');
box.textContent = 'Broken Game';
sdk.stage.el().append(box);
console.error('boom-from-card');
fetch('/gh/does-not-exist.png').catch(() => {});
`, nil)
	badSrv, err := ListenGame(badDir, 0, GameOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer badSrv.Close()
	badOut := filepath.Join(badDir, "preview", "game-shots")
	badResults, err := RunGamePreview(context.Background(), GameDriveOptions{
		Chrome:      chrome,
		Origin:      badSrv.Origin,
		Locale:      "zh-Hant",
		Mode:        "normal",
		Shots:       shots[:1],
		OutDir:      badOut,
		SettleDelay: 300 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	badRep := BuildGamePreviewReport(badDir, badOut, "zh-Hant", "normal", badResults)
	if badRep.Status != "error" || badRep.ErrorCount < 2 {
		t.Fatalf("expected console + network errors for broken card, got %+v", badRep)
	}
}

func TestEnginePreviewValidatesBeforeRange(t *testing.T) {
	dir := t.TempDir()
	h := gameAssetsHandler(dir)
	for _, valid := range []bool{false, true} {
		body := "#?RADIANCE\nFORMAT=32-bit_rle_rgbe\n\n-Y 1 +X 1\n\x10\x10\x10"
		if valid {
			body += "\x80"
		}
		if err := os.WriteFile(filepath.Join(dir, "sky.hdr"), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("GET", "/sky.hdr", nil)
		req.Header.Set("Range", "bytes=0-2")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if !valid && w.Code < 400 {
			t.Errorf("served invalid range %d", w.Code)
		}
		if valid && (w.Code != 206 || w.Body.String() != "#?R" || w.Header().Get("Content-Type") != "application/octet-stream" || w.Header().Get("X-Content-Type-Options") != "nosniff") {
			t.Errorf("response %d %v", w.Code, w.Header())
		}
	}
}
