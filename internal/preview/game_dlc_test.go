package preview

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

// A card that switches its author's DLC must work the same here as on the
// platform: a click is required, its save runs first, and the page reloads once.
func TestGameSDKAuthorDLCInChrome(t *testing.T) {
	chrome, err := FindChrome()
	if err != nil {
		t.Skip("no local Chrome found:", err)
	}
	dir := writeGameFixture(t, `window.sdk.stage.open('full');`, nil)
	srv := httptest.NewServer(GameHandler(dir, GameOptions{}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	allocCtx, cancelAlloc := gameAllocator(ctx, chrome)
	defer cancelAlloc()
	tabCtx, cancelTab := chromedp.NewContext(allocCtx)
	defer cancelTab()

	open := func(query string) {
		t.Helper()
		if err := chromedp.Do(tabCtx, chromedp.Navigate(srv.URL+"/"+query)); err != nil {
			t.Fatal(err)
		}
		if err := waitFor(tabCtx, `!!window.sdk`, 10*time.Second); err != nil {
			t.Fatal(err)
		}
	}
	run := func(click bool, body string) string {
		t.Helper()
		got, err := chromedp.Run(tabCtx, chromedp.Evaluate[string](`(async () => { const dlc = window.sdk.workshop.dlc;
const code = (p) => p.then(() => 'ok', (e) => e.code + (e.data?.reason ? '/' + e.data.reason : ''));
`+body+` })()`, chromedp.EvalAwaitPromise, func(p *runtime.EvaluateParams) { p.UserGesture = &click }))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	expect := func(step, got, want string) {
		t.Helper()
		if got != want {
			t.Fatalf("%s = %q, want %q", step, got, want)
		}
	}

	open("")
	expect("no click", run(false, `return code(dlc.set((await dlc.list()).items[0].workshopId, true, { beforeReload() {} }))`), "UNAUTHORIZED/gesture")
	expect("samples", run(false, `return (await dlc.list()).items.map((i) => [i.enabled, i.loaded, i.needsConfirmation, !!i.name].join()).join(' ')`),
		"false,false,false,true true,true,false,true false,true,true,false")
	expect("save missing or failing", run(true, `const id = (await dlc.list()).items[0].workshopId;
const missing = await code(dlc.set(id, true)); const failed = await code(dlc.set(id, true, { beforeReload() { throw 1 } }));
return [missing, failed, (await dlc.list()).items[0].enabled].join(' ')`), "HOST_DENIED/reload HOST_DENIED/reload false")
	expect("lore only confirms without a reload", run(true, `const r = await dlc.set((await dlc.list()).items[2].workshopId, true);
return [r.applied.display, r.applied.lore, r.items[2].enabled, !!r.items[2].name].join()`), "none,next_send,true,true")
	expect("enable", run(true, `window.__before = true; const r = await dlc.set((await dlc.list()).items[0].workshopId, true, { beforeReload() { sessionStorage.setItem('at', 'lobby') } });
return [r.applied.display, r.items[0].loaded, await code(window.sdk.context.run('a', {}))].join()`), "reload,false,BUSY")
	if err := waitFor(tabCtx, `!!window.sdk && !window.__before`, 10*time.Second); err != nil {
		t.Fatal("the page did not reload:", err)
	}
	expect("after the reload", run(false, `const i = (await dlc.list()).items[0]; return [i.enabled, i.loaded, sessionStorage.getItem('at')].join()`), "true,true,lobby")

	expect("another save keeps its own switches", run(false, `const saved = await window.sdk.archive.save('one');
const other = (await dlc.list()).items[0].enabled; await window.sdk.archive.open(saved.id); return [other, (await dlc.list()).items[0].enabled].join()`), "false,true")

	expect("changing save meanwhile drops the switch", run(true, `const before = (await window.sdk.archive.list()).items.find((i) => i.isCurrent).id;
const got = await code(dlc.set((await dlc.list()).items[1].workshopId, false, { async beforeReload() { await window.sdk.archive.save('two'); } }));
const other = (await dlc.list()).items[1].enabled; await window.sdk.archive.open(before); return [got, other, (await dlc.list()).items[1].enabled].join()`), "HOST_DENIED,true,true")

	open("?dlc=before-start&dlcConfirm=deny")
	expect("before a chat", run(false, `return (await dlc.list()).items.map((i) => i.enabled).join() + '|'`), ",,|")
	open("?dlc=off")
	expect("unsupported host", run(false, `return code(dlc.list())`), "HOST_DENIED")
}
