package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/component"
	"github.com/hearthroom/cli/internal/output"
)

func replayCLI(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	app := &App{Out: output.Printer{Out: &stdout, Err: &stderr}}
	cmd := app.rootCommand()
	cmd.SetArgs(append([]string{"--config-dir", t.TempDir()}, args...))
	err := cmd.Execute()
	return stdout.String(), err
}

func writeReplay(t *testing.T, dir, name, text string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

const definitionPath = "assets/game/definition.mjs"

func replayFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	dir := "assets/components/official/game-core@1.0.0"
	core := `
 export const hashState = async () => 'ok';
 export function createGame(def){
    if (!def.initial) throw Error("fake private error "+'x'.repeat(180000))
    const rows=[], state=def.initial()
    return {state, log:()=>rows, replay:()=>state, dispatch(name,args,{source}){
      rows.push({name,args,source})
      return {ok:true, events:def.commands[name].apply(state,args)}
    }}
 }`
	writeReplay(t, root, dir+"/dist/index.mjs", core)
	lock := component.Lock{Version: 1, Hosting: component.Hosting{Assets: "library"}, Components: []component.Locked{{
		ID: "official/game-core", Version: "1.0.0", Source: "github:hearthroom/components", Commit: strings.Repeat("a", 40), ManifestSHA256: strings.Repeat("b", 64), Dir: dir,
		Files: []component.LockFileEntry{{Path: "dist/index.mjs", SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(core)))}}}}}
	if err := component.SaveLock(root, lock); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestReplayDefinitionDiagnostics(t *testing.T) {
	root := replayFixture(t)
	for _, tc := range []struct{ src, want string }{
		{"missing", "missing"}, {"", "export default"}, {"export default {}", "invalid"}, {"export default null", "invalid"}, {"throw Error('fake private error')", "load"},
	} {
		if tc.src != "missing" {
			writeReplay(t, root, definitionPath, tc.src)
		}
		_, err := replayCLI(t, "game", "test", root)
		if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), definitionPath) || len(err.Error()) > 320 || strings.Contains(err.Error(), "fake private") {
			t.Errorf("want short %q diagnosis, got %.220v", tc.want, err)
		}
	}
}

func TestReplayTrace(t *testing.T) {
	root := replayFixture(t)
	log := writeReplay(t, root, "input.json", `{"seed":"privateSeed","commands":[{"name":"move","args":{"note":"privateNote"}}]}`)
	replies := writeReplay(t, root, "calls.json", `[{"name":"move","args":{"note":"privateNote"},"valid":true}]`)
	trace := func(name, amount string, values bool) string {
		writeReplay(t, root, definitionPath, `export default {id:"demo",saveVersion:1,initial:()=>({stats:{score:0},notes:[]}),
 commands:{move:{apply(s,a){s.stats.score+=`+amount+`;s.notes.push(a.note);return [{type:'step:done',note:a.note}]}}}}`)
		path := filepath.Join(root, name)
		args := []string{"--json", "game", "test", root, "--log", log, "--replies", replies, "--trace", path}
		if values {
			args = append(args, "--trace-value", "/stats/score")
		}
		out, err := replayCLI(t, args...)
		if err != nil || !json.Valid([]byte(out)) || strings.Contains(out, "changes") {
			t.Fatalf("test %s %v", out, err)
		}
		raw, err := os.ReadFile(path)
		if err != nil || !json.Valid(raw) || bytes.Contains(raw, []byte("private")) || !bytes.Contains(raw, []byte("step:done")) || !bytes.Contains(raw, []byte("/stats/score")) || bytes.Contains(raw, []byte(amount)) != values {
			t.Fatalf("trace: %s %v", raw, err)
		}
		if _, err := replayCLI(t, args...); err == nil {
			t.Fatal("overwrote an existing file")
		}
		return path
	}
	a, b := trace("a", "74562", false), trace("b", "74563", false)
	c, d := trace("c", "74562", true), trace("d", "74563", true)
	t.Setenv("PATH", t.TempDir())
	t.Setenv("HEARTHROOM_API", "invalid")
	out, err := replayCLI(t, "game", "compare", a, b)
	if err != nil || !strings.Contains(out, "not recorded") {
		t.Fatalf("%q %v", out, err)
	}
	out, err = replayCLI(t, "game", "compare", c, d)
	if err != nil || !strings.HasPrefix(out, "Step 1") || !strings.Contains(strings.Split(out, "\n")[0], "/stats/score") {
		t.Fatalf("%q %v", out, err)
	}
	out, err = replayCLI(t, "--json", "game", "compare", a, c)
	if err != nil || !json.Valid([]byte(out)) || !strings.Contains(out, "incompatible") {
		t.Fatalf("%q %v", out, err)
	}
}

func TestReplayTraceSelector(t *testing.T) {
	root := replayFixture(t)
	log := writeReplay(t, root, "moves", `[{"name":"move","args":{}}]`)
	writeReplay(t, root, definitionPath, `export default {id:"demo",saveVersion:1,initial:()=>({note:"private",score:0,items:[1,2]}),commands:{move:{apply(s){s.score++;return []}}}}`)
	for i, selector := range []string{"/note", "/typo", "/score/x", "/items/length"} {
		file := filepath.Join(root, fmt.Sprint(i))
		_, err := replayCLI(t, "game", "test", root, "--log", log, "--trace", file, "--trace-value", selector)
		if err == nil || strings.Contains(err.Error(), "private") {
			t.Errorf("expected clear numeric field diagnostic: %v", err)
		}
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Error("should not create misleading trace")
		}
	}
}
