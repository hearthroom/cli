package preview

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"github.com/hearthroom/cli/internal/check"
)

// The synthetic SDK offers every open capability the sandbox contract declares, so a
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
		Set           []string `json:"set"`
		Saved         int      `json:"saved"`
		Rooms         []string `json:"rooms"`
	}
	contract := check.ContractFacts()
	names, _ := json.Marshal(slices.DeleteFunc(slices.Clone(contract.SDK.Capabilities), func(name string) bool {
		// version is a value, not a call; a name that is not open yet may be missing
		return name == "version" || slices.Contains(contract.Unreleased, "method:"+name)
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
    set: [
      await outcome(() => sdk.workshop.dlc.set(id, true, { beforeReload: () => { saved++; } })),
      await outcome(() => sdk.workshop.dlc.set('not-an-id', true)),
      await outcome(() => sdk.workshop.dlc.set(id, 'yes')),
      await outcome(() => sdk.workshop.dlc.set(id, true, { beforeReload: 1 })),
    ],
    saved,
    rooms: [
      String(sdk.capabilities().rooms),
      await outcome(() => sdk.room.info()),
      await outcome(() => sdk.room.create({ capacity: 4 })),
      await outcome(() => sdk.room.data.set('a', 1)),
    ],
  };
})()`
	got := runInGamePreview[result](t, chrome, dir, "", script)[0]
	if len(got.Missing) != 0 {
		t.Errorf("capabilities missing from the synthetic SDK: %v", got.Missing)
	}
	if !reflect.DeepEqual(got.Rooms, []string{"false", "NOT_SUPPORTED", "NOT_SUPPORTED", "NOT_SUPPORTED"}) {
		t.Errorf("rooms outcomes %v", got.Rooms)
	}
	if !got.Channels {
		t.Error("channels is simulated but not announced")
	}
	if !got.RunningBubble || !reflect.DeepEqual(got.ShowRunning, []string{"undefined", "undefined", "INVALID_ARGS"}) {
		t.Errorf("showRunning: capability %v, outcomes %v", got.RunningBubble, got.ShowRunning)
	}
	// Without a player click a switch is refused before the card saves; wrong arguments are reported first.
	if !reflect.DeepEqual(got.Set, []string{"UNAUTHORIZED", "INVALID_ARGS", "INVALID_ARGS", "INVALID_ARGS"}) || got.Saved != 0 {
		t.Errorf("dlc.set outcomes %v, saved %d", got.Set, got.Saved)
	}

	// Without contexts there is no running bubble to hide, as on the play page.
	off := runInGamePreview[result](t, chrome, dir, "?mode=no-contexts", script)[0]
	if off.Channels {
		t.Error("channels is announced without contexts")
	}
	if off.RunningBubble || !reflect.DeepEqual(off.ShowRunning, []string{"NOT_SUPPORTED", "NOT_SUPPORTED", "NOT_SUPPORTED"}) {
		t.Errorf("without contexts: capability %v, outcomes %v", off.RunningBubble, off.ShowRunning)
	}
}

// runInGamePreview opens the preview of dir and evaluates each script in turn,
// reloading the page between them.
func runInGamePreview[T any](t *testing.T, chrome, dir, query string, scripts ...string) []T {
	t.Helper()
	srv := httptest.NewServer(GameHandler(dir, GameOptions{}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	allocCtx, cancelAlloc := gameAllocator(ctx, chrome)
	defer cancelAlloc()
	tabCtx, cancelTab := chromedp.NewContext(allocCtx)
	defer cancelTab()
	var out []T
	for _, script := range scripts {
		if err := chromedp.Do(tabCtx, chromedp.Navigate(srv.URL+"/"+query)); err != nil {
			t.Fatal(err)
		}
		if err := waitFor(tabCtx, `!!window.sdk && window.__hrGamePreview?.getFacts().historyAvailable === true`, 10*time.Second); err != nil {
			t.Fatal(err)
		}
		got, err := chromedp.Run(tabCtx, chromedp.Evaluate[T](script, chromedp.EvalAwaitPromise))
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, got)
	}
	return out
}

// Saves carry a version, as the sandbox contract describes.
func TestGameSDKSaveVersions(t *testing.T) {
	chrome, err := FindChrome()
	if err != nil {
		t.Skip("no local Chrome found:", err)
	}
	dir := writeGameFixture(t, `window.sdk.stage.open('full');`, nil)
	const outcome = `const { save } = window.sdk;
  const outcome = async (run) => { try { return String(await run()); } catch (e) { return e.code || String(e); } };`
	got := runInGamePreview[[]string](t, chrome, dir, "", `(async () => {
  `+outcome+`
  const out = [String(window.sdk.capabilities().saveGuard), String(save.version('a'))];
  // Saves in a row need not wait for each other.
  const first = save.set('a', 1, { ifVersion: null });
  const v1 = save.version('a');
  const second = save.set('a', 2, { ifVersion: v1 });
  const v2 = save.version('a');
  await Promise.all([first, second]);
  out.push(String(/^[A-Za-z0-9_-]{1,64}$/.test(v1) && v1 !== v2));
  // An old version writes nothing.
  out.push(await outcome(() => save.set('a', 3, { ifVersion: v1 })), String(save.get('a')), String(save.version('a') === v2));
  out.push(await outcome(() => save.remove('a', { ifVersion: null })), String(save.get('a')));
  // A write without it always goes through; the next one with it is refused once.
  await save.set('a', 4);
  out.push(await outcome(() => save.set('a', 5, { ifVersion: save.version('a') })), String(save.get('a')));
  out.push(await outcome(() => save.set('a', 6, { ifVersion: save.version('a') })), String(save.get('a')));
  out.push(await outcome(() => save.set('a', 7, { ifVersion: 1 })), await outcome(() => save.version('b.c')));
  return out;
})()`, `(async () => {
  `+outcome+`
  const out = [String(save.get('a')), String(save.version('a') !== null)];
  out.push(await outcome(() => save.remove('a', { ifVersion: save.version('a') })), String(save.get('a')), String(save.version('a')));
  return out;
})()`)
	want := [][]string{
		{"true", "null", "true", "OUTDATED", "2", "true", "OUTDATED", "2", "OUTDATED", "4", "undefined", "6", "INVALID_ARGS", "INVALID_ARGS"},
		{"6", "true", "undefined", "undefined", "null"}, // after a reload
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}

	// A host without this refuses before anything is written.
	off := runInGamePreview[[]string](t, chrome, dir, "?saveGuard=off", `(async () => {
  `+outcome+`
  const out = [String(window.sdk.capabilities().saveGuard), await outcome(() => save.version('a'))];
  out.push(await outcome(() => save.set('a', 1, { ifVersion: null })), await outcome(() => save.remove('a', { ifVersion: null })), String(save.get('a')));
  out.push(await outcome(() => save.set('a', 2)), String(save.get('a')));
  return out;
})()`)[0]
	if want := []string{"false", "NOT_SUPPORTED", "NOT_SUPPORTED", "NOT_SUPPORTED", "undefined", "undefined", "2"}; !reflect.DeepEqual(off, want) {
		t.Errorf("without versions: got %q, want %q", off, want)
	}
}

// A seat that reads the shared event stream is sent what the play page sends it.
func TestGameSDKChannelInChrome(t *testing.T) {
	chrome, err := FindChrome()
	if err != nil {
		t.Skip("no local Chrome found:", err)
	}
	dir := writeGameFixture(t, `window.sdk.stage.open('full');`, nil)
	if err := os.MkdirAll(filepath.Join(dir, "contexts"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"wolf.json":     `{"id":"wolf","name":"Wolf","history":{"from":"channel","select":{"audience":["all","wolves"]},"render":"[{{kind}}] {{speaker}}: {{text}}","fold":{"marker":"dawn"}}}`,
		"villager.json": `{"id":"villager","name":"Villager","history":{"from":"channel","select":{"audience":["all"],"kinds":["speech"]},"render":"{{speaker}}: {{text}}"},"preset":"villager.preset.json"}`,
		"flaky.json":    `{"id":"flaky","name":"Flaky","history":{"from":"channel","select":{"audience":["all"]},"render":"{{text}}"}}`,
		"narrator.json": `{"id":"narrator","name":"Narrator","history":"append"}`,
		// Not a declaration: its text must stay out of the page.
		"villager.preset.json": `{"id":"secret-preset","history":{"from":"channel"}}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, "contexts", name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "preview"), 0o755); err != nil {
		t.Fatal(err)
	}
	replies := `{"flaky":[{"status":"failed"},{"text":" ","toolCall":{"valid":false}},{"text":"ok"}],"broken":[{"status":"failed"}]}`
	if err := os.WriteFile(filepath.Join(dir, "preview", "game-replies.json"), []byte(replies), 0o644); err != nil {
		t.Fatal(err)
	}
	// The folder name is a path, not a pattern.
	bracketed := filepath.Join(filepath.Dir(dir), "[R18] seats [v2")
	if err := os.Rename(dir, bracketed); err != nil {
		t.Fatal(err)
	}
	dir = bracketed
	page, err := RenderGamePreviewHTML(dir, GameOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(page, "secret-preset") {
		t.Error("a preset reached the preview page")
	}
	broken := writeGameFixture(t, `window.sdk.stage.open('full');`, map[string]string{"../contexts/seat.json": `{"id":"seat","history":{"from":"channel","render":"{{text}}"}}`})
	if _, err := RenderGamePreviewHTML(broken, GameOptions{}); err == nil || !strings.Contains(err.Error(), "seat.json") {
		t.Errorf("a declaration without select: err = %v", err)
	}

	const helpers = `
  const sdk = window.sdk;
  const out = {};
  const code = async (run) => { try { await run(); return 'ok'; } catch (e) { return e.code || String(e); } };
  const ev = (kind, audience, text, speaker) => ({ kind, audience, text, speaker });
  const sent = async (id, options) => (await sdk.context.list(id, options)).entries.filter((e) => e.role === 'user').map((e) => e.content);
`
	first := `(async () => {` + helpers + `
  // Each turn: the events this seat may see since its last call, then vars.
  out.seqs = String([
    (await sdk.channel.append(ev('speech', ['all'], 'hello', 'Ann'))).seq,
    (await sdk.channel.append([ev('night', ['wolves'], 'bite Bob', 'Wolf'), ev('speech', ['all'], 'morning', 'Bob')])).seq,
  ]);
  await sdk.context.run('wolf', {});
  await sdk.context.run('villager', { day: 1 });
  await sdk.channel.append(ev('speech', ['all'], 'again', 'Ann'));
  await sdk.context.run('villager', {});
  await sdk.context.run('villager', {});
  await sdk.context.run('narrator', { day: 1 });
  out.wolf = await sent('wolf');
  out.villager = await sent('villager');
  out.narrator = (await sdk.context.list('narrator')).entries.length;
  out.leaked = (await sdk.context.list('villager')).entries.some((e) => 'channel' in e);
  out.vars = JSON.stringify((await sdk.context.list('villager')).entries[0].vars);

  // A failed call, or a blank one with an invalid tool call, has not used up its events.
  for (let i = 0; i < 4; i++) await sdk.context.run('flaky', {});
  out.flaky = await sent('flaky');

  // A mock reply that only names a failure is one: no text and no tool call.
  const failed = await sdk.context.run('broken', {}, { tool: 'weather' });
  out.failed = JSON.stringify([failed.status, failed.text, failed.toolCall]);

  // Vars read as the platform writes them: keys sorted, <, > and & escaped.
  await sdk.context.run('flaky', { b: 1, 10: [{ d: 1, c: '<&>' }], 2: 0, gone: undefined });
  out.sorted = (await sent('flaky')).at(-1);

  // A marker removes the earlier events its audience covers, for seats that see it.
  await sdk.channel.append(ev('dawn', ['wolves'], 'summary', 'GM'));
  await sdk.context.run('wolf', {});
  out.folded = await sent('wolf');

  // Going back drops the calls made since; writing on starts a branch.
  const token = (await sdk.channel.checkpoint()).token;
  await sdk.channel.append(ev('speech', ['all'], 'abandoned', 'Ann'));
  await sdk.context.run('villager', {});
  await sdk.channel.restore(token);
  out.restored = (await sent('villager')).length;
  out.branchSeq = String((await sdk.channel.append(ev('speech', ['all'], 'other way', 'Bob'))).seq);
  await sdk.context.run('villager', {});
  out.branch = (await sent('villager')).at(-1);

  // A new game starts empty; the save still leads back.
  await sdk.channel.restore(null);
  out.newGame = (await sent('villager')).length;
  await sdk.context.run('villager', { day: 1 });
  out.newGameTurn = await sent('villager');
  await sdk.channel.restore(null);
  out.newerGame = (await sent('villager')).length;
  await sdk.channel.restore(token);
  out.back = (await sent('villager')).length;

  // Dropping an instance forgets its calls: the next one reads the stream from the start.
  await sdk.context.run('villager', {}, { instance: 'b' });
  await sdk.context.drop('villager');
  out.dropped = (await sent('villager')).length;
  out.kept = (await sent('villager', { instance: 'b' })).length;
  await sdk.context.run('villager', {});
  out.reread = await sent('villager');
  out.dropCodes = [
    await code(() => sdk.context.drop('nobody')),
    await code(() => sdk.context.drop('main')),
    await code(() => sdk.context.drop('villager', { seat: 'b' })),
  ];

  // Saves: at most 16, each one its own, only in its own conversation.
  const extra = (await sdk.channel.checkpoint()).token;
  await sdk.channel.unpin(extra);
  out.tokenCodes = [
    await code(() => sdk.channel.restore(extra)),
    await code(() => sdk.channel.unpin(extra)),
    await code(() => sdk.channel.unpin(null)),
    await code(() => sdk.channel.restore(3)),
    await code(() => sdk.channel.checkpoint({ source: 'some-dlc' })),
  ];
  for (let i = 0; i < 15; i++) await sdk.channel.checkpoint();
  out.sixteenth = await code(() => sdk.channel.restore(token));
  const last = (await sdk.channel.checkpoint()).token;
  out.seventeenth = await code(() => sdk.channel.restore(token));
  sessionStorage.setItem('last-token', last);

  const good = ev('speech', ['all'], 'x');
  const before = (await sdk.channel.append(good)).seq;
  out.eventCodes = [];
  for (const bad of [
    null, [], Array(65).fill(good), [good, { ...good, kind: 'a b' }], { ...good, audience: [] }, { ...good, audience: Array.from({ length: 17 }, (_, i) => 'a' + i) },
    { ...good, audience: ['座位'] }, { ...good, text: '字'.repeat(683) }, { ...good, text: 'a\u0000' }, { ...good, speaker: 'x'.repeat(65) },
    { ...good, meta: [] }, { ...good, meta: { v: 'x'.repeat(512) } },
  ]) out.eventCodes.push(await code(() => sdk.channel.append(bad)));
  out.limits = await code(() => sdk.channel.append({ ...good, text: '字'.repeat(682), speaker: '😀'.repeat(64), meta: { v: 1 } }));
  // A refused batch writes nothing.
  out.wrote = (await sdk.channel.append(good)).seq - before;
  return out;
})()`
	second := `(async () => {` + helpers + `
  // The stream and its saves outlive a reload and stay with their conversation.
  const last = sessionStorage.getItem('last-token');
  out.reloaded = await code(() => sdk.channel.restore(last));
  out.back = (await sent('villager')).length;
  await sdk.archive.fork();
  out.forked = await code(() => sdk.channel.restore(last));
  out.branchSeq = String((await sdk.channel.append(ev('speech', ['all'], 'x'))).seq);
  return out;
})()`
	type result struct {
		Seqs        string   `json:"seqs"`
		Wolf        []string `json:"wolf"`
		Villager    []string `json:"villager"`
		Narrator    int      `json:"narrator"`
		Leaked      bool     `json:"leaked"`
		Vars        string   `json:"vars"`
		Flaky       []string `json:"flaky"`
		Failed      string   `json:"failed"`
		Sorted      string   `json:"sorted"`
		Folded      []string `json:"folded"`
		Restored    int      `json:"restored"`
		BranchSeq   string   `json:"branchSeq"`
		Branch      string   `json:"branch"`
		NewGame     int      `json:"newGame"`
		NewGameTurn []string `json:"newGameTurn"`
		NewerGame   int      `json:"newerGame"`
		Back        int      `json:"back"`
		Dropped     int      `json:"dropped"`
		Kept        int      `json:"kept"`
		Reread      []string `json:"reread"`
		DropCodes   []string `json:"dropCodes"`
		TokenCodes  []string `json:"tokenCodes"`
		Sixteenth   string   `json:"sixteenth"`
		Seventeenth string   `json:"seventeenth"`
		EventCodes  []string `json:"eventCodes"`
		Limits      string   `json:"limits"`
		Wrote       int      `json:"wrote"`
		Reloaded    string   `json:"reloaded"`
		Forked      string   `json:"forked"`
	}
	const bad, gone = "INVALID_ARGS", "CONTEXT_UNAVAILABLE"
	got := runInGamePreview[result](t, chrome, dir, "", first, second)
	want := []result{{
		Seqs:        "1,3",
		Wolf:        []string{"[speech] Ann: hello\n[night] Wolf: bite Bob\n[speech] Bob: morning"},
		Villager:    []string{"Ann: hello\nBob: morning\n\n{\"day\":1}", "Ann: again", "{}"},
		Narrator:    2,
		Vars:        `{"day":1}`,
		Flaky:       []string{"hello\nmorning\nagain", "hello\nmorning\nagain", "hello\nmorning\nagain", "{}"},
		Failed:      `["failed","",null]`,
		Sorted:      `{"10":[{"c":"\u003c\u0026\u003e","d":1}],"2":0,"b":1}`,
		Folded:      []string{"[speech] Ann: hello\n[speech] Bob: morning", "[speech] Ann: again\n[dawn] GM: summary"},
		Restored:    3,
		BranchSeq:   "7",
		Branch:      "Bob: other way",
		NewGameTurn: []string{`{"day":1}`},
		Back:        3,
		Kept:        1,
		Reread:      []string{"Ann: hello\nBob: morning\nAnn: again"},
		DropCodes:   []string{gone, bad, bad},
		TokenCodes:  []string{gone, gone, bad, bad, gone},
		Sixteenth:   "ok",
		Seventeenth: gone,
		EventCodes:  slices.Repeat([]string{bad}, 12),
		Limits:      "ok",
		Wrote:       2,
	}, {
		Back:      1,
		Reloaded:  "ok",
		Forked:    gone,
		BranchSeq: "1",
	}}
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("page %d:\n got %+v\nwant %+v", i+1, got[i], want[i])
		}
	}

	type refused struct {
		Codes []string `json:"codes"`
	}
	off := runInGamePreview[refused](t, chrome, dir, "?mode=no-contexts", `(async () => {`+helpers+`
  return { codes: [
    await code(() => sdk.channel.append(ev('speech', ['all'], 'x'))), await code(() => sdk.channel.checkpoint()),
    await code(() => sdk.channel.restore(null)), await code(() => sdk.channel.unpin('x')), await code(() => sdk.context.drop('wolf')),
  ] };
})()`)[0]
	if !reflect.DeepEqual(off.Codes, slices.Repeat([]string{"NOT_SUPPORTED"}, 5)) {
		t.Errorf("without contexts: %v", off.Codes)
	}
}

// Built-in mock replies take the next option on each call, so a card that refuses
// a choice no longer allowed gets another one when it asks again.
func TestGameSDKMockRepliesTakeTurnsInChrome(t *testing.T) {
	chrome, err := FindChrome()
	if err != nil {
		t.Skip("no local Chrome found:", err)
	}
	dir := writeGameFixture(t, `window.sdk.stage.open('full');`, nil)
	manifest := `{"formatVersion":1,"name":"Vote","language":"en","tools":[
  {"name":"vote","schema":{"type":"object","required":["target","seat","weight"],"properties":{
    "target":{"type":"string","enum":["ann","bob","cat"]},
    "seat":{"type":"integer","minimum":1,"maximum":2},
    "weight":{"type":"integer","minimum":5}}}},
  {"name":"speak","schema":{"type":"object","required":["mood"],"properties":{"mood":{"enum":["calm","angry"]}}}}
]}`
	if err := os.WriteFile(filepath.Join(dir, "card.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	const helpers = `
  const sdk = window.sdk;
  const run = async (tool, instance, idempotencyKey) => Object.values((await sdk.context.run('seat', {}, { tool, instance, idempotencyKey })).toolCall.args).join('/');
  const say = async (tool) => { let got; const off = sdk.on('message:done', (m) => { got = m.toolCall.args.target; }); await sdk.message.send('x', { tool }); off(); return got; };
`
	got := runInGamePreview[[]string](t, chrome, dir, "", `(async () => {`+helpers+`
  return [
    await run('vote', 'a'), await run('speak', 'a'), await run('vote', 'a', 'retry'), await run('vote', 'a'),
    // The same key is the same call; another seat has its own turn.
    await run('vote', 'a', 'retry'), await run('vote', 'a'), await run('vote', 'b'),
    await say('vote'), await say('vote'),
  ];
})()`, `(async () => {`+helpers+`return [await run('vote', 'a'), await say('vote')]; })()`)
	want := [][]string{
		{"1/ann/5", "calm", "2/bob/5", "1/cat/5", "2/bob/5", "2/ann/5", "1/ann/5", "ann", "bob"},
		{"1/bob/5", "cat"}, // a reload carries on
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
}
