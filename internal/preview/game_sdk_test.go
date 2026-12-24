package preview

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"github.com/hearthroom/cli/internal/check"
)

// The synthetic SDK offers every capability the sandbox contract declares, so a
// card that calls one does not crash in preview only.
func TestGameSDKOffersContractCapabilities(t *testing.T) {
	chrome, err := FindChrome()
	if err != nil {
		t.Skip("no local Chrome found:", err)
	}
	dir := writeGameFixture(t, `window.sdk.stage.open('full');`, nil)

	type result struct {
		Missing       []string `json:"missing"`
		RunningBubble bool     `json:"runningBubble"`
		Channels      bool     `json:"channels"`
		ShowRunning   []string `json:"showRunning"`
		List          any      `json:"list"`
		Set           []string `json:"set"`
		Saved         int      `json:"saved"`
	}
	// version is a value. Event channels are not simulated: capabilities().channels
	// is not true in preview, which is what a card checks before using them.
	notCalled := []string{"version", "channel.append", "channel.checkpoint", "channel.restore", "channel.unpin", "context.drop"}
	names, _ := json.Marshal(slices.DeleteFunc(slices.Clone(check.ContractFacts().SDK.Capabilities), func(name string) bool {
		return slices.Contains(notCalled, name)
	}))
	script := `(async () => {
  const sdk = window.sdk;
  const outcome = async (run) => { try { return String(await run()); } catch (e) { return e.code || String(e); } };
  const id = '0a1b2c3d-0a1b-4c3d-8e9f-0a1b2c3d4e5f';
  let saved = 0;
  return {
    missing: ` + string(names) + `.filter((name) => typeof name.split('.').reduce((at, key) => at?.[key], sdk) !== 'function'),
    runningBubble: sdk.capabilities().runningBubble,
    channels: !!sdk.capabilities().channels,
    showRunning: [
      await outcome(() => sdk.context.showRunning(false)),
      await outcome(() => sdk.context.showRunning(true)),
      await outcome(() => sdk.context.showRunning(0)),
    ],
    list: await sdk.workshop.dlc.list(),
    set: [
      await outcome(() => sdk.workshop.dlc.set(id, true, { beforeReload: () => { saved++; } })),
      await outcome(() => sdk.workshop.dlc.set('not-an-id', true)),
      await outcome(() => sdk.workshop.dlc.set(id, 'yes')),
      await outcome(() => sdk.workshop.dlc.set(id, true, { beforeReload: 1 })),
    ],
    saved,
  };
})()`
	run := func(query string) result {
		srv := httptest.NewServer(GameHandler(dir, GameOptions{}))
		defer srv.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		allocCtx, cancelAlloc := gameAllocator(ctx, chrome)
		defer cancelAlloc()
		tabCtx, cancelTab := chromedp.NewContext(allocCtx)
		defer cancelTab()
		if err := chromedp.Do(tabCtx, chromedp.Navigate(srv.URL+"/"+query)); err != nil {
			t.Fatal(err)
		}
		if err := waitFor(tabCtx, `!!window.sdk && !!window.__hrGamePreview`, 10*time.Second); err != nil {
			t.Fatal(err)
		}
		got, err := chromedp.Run(tabCtx, chromedp.Evaluate[result](script, chromedp.EvalAwaitPromise))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	got := run("")
	if len(got.Missing) != 0 {
		t.Errorf("capabilities missing from the synthetic SDK: %v", got.Missing)
	}
	if got.Channels {
		t.Error("channels is announced but not simulated")
	}
	if !got.RunningBubble || !reflect.DeepEqual(got.ShowRunning, []string{"undefined", "undefined", "INVALID_ARGS"}) {
		t.Errorf("showRunning: capability %v, outcomes %v", got.RunningBubble, got.ShowRunning)
	}
	// The preview has no DLC: an empty list, and changing one is refused before the card saves.
	if !reflect.DeepEqual(got.List, map[string]any{"items": []any{}, "canChange": false}) {
		t.Errorf("dlc.list = %v", got.List)
	}
	if !reflect.DeepEqual(got.Set, []string{"HOST_DENIED", "INVALID_ARGS", "INVALID_ARGS", "INVALID_ARGS"}) || got.Saved != 0 {
		t.Errorf("dlc.set outcomes %v, saved %d", got.Set, got.Saved)
	}

	// Without contexts there is no running bubble to hide, as on the play page.
	off := run("?mode=no-contexts")
	if off.RunningBubble || !reflect.DeepEqual(off.ShowRunning, []string{"NOT_SUPPORTED", "NOT_SUPPORTED", "NOT_SUPPORTED"}) {
		t.Errorf("without contexts: capability %v, outcomes %v", off.RunningBubble, off.ShowRunning)
	}
}
