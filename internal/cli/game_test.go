package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/auth"
	"github.com/hearthroom/cli/internal/output"
)

func TestGameCheckReportsUnknownTagAndAcceptsKnownTag(t *testing.T) {
	root := t.TempDir()
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("rules.json", `{"pageMode":"sandbox","rules":[]}`)
	write("definition.md", "A game card")
	write("variables.json", `{"convention":"plain","data":{"turn":0}}`)
	check := func(tags string) ([]byte, error) {
		t.Helper()
		write("card.json", `{"formatVersion":1,"name":"Pier fixture","game":{"engine":"dom","howToPlay":"Walk to the pier","tags":`+tags+`}}`)
		var stdout, stderr bytes.Buffer
		app := &App{Out: output.Printer{Out: &stdout, Err: &stderr}}
		cmd := app.rootCommand()
		cmd.SetArgs([]string{"--config-dir", t.TempDir(), "--json", "game", "check", root})
		err := cmd.Execute()
		return stdout.Bytes(), err
	}
	data, err := check("[99999999]")
	if err == nil || !json.Valid(data) || !bytes.Contains(data, []byte("GAME_TAG_UNKNOWN")) {
		t.Fatalf("unknown tag: %s, %v", data, err)
	}
	data, err = check("[21,19]")
	if err != nil || !json.Valid(data) {
		t.Fatalf("known ordered tags: %s, %v", data, err)
	}
}

func TestReviewGameDecisionUsesSignedInReviewerAndExplicitRevision(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	srv, got := reviewAIServer(t, 200, `{"status":"confirmed"}`)
	args := []string{"review", "game", "100001", "--confirm", "--reason", "Verified a playable round", "--version-id", "version-1", "--generation", "generation-1"}
	if _, _, err := runCLI(t, reviewAIArgs(srv, cfg, args...)...); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"action": "confirm", "reason": "Verified a playable round", "versionId": "version-1", "generation": "generation-1"}
	if len(*got) != 1 || (*got)[0].method != "POST" || (*got)[0].path != "/v1/review/games/100001" || !reflect.DeepEqual((*got)[0].body, want) {
		t.Fatalf("requests = %+v", *got)
	}
}

func TestGameCheckReportsOversizedLiteralSave(t *testing.T) {
	dir := t.TempDir()
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("card.json", `{"formatVersion":1,"name":"Save fixture","game":{"engine":"dom","howToPlay":"Save the round.","tags":[19]}}`)
	write("variables.json", `{"convention":"plain","data":{"turn":1}}`)
	write("rules.json", `{"pageMode":"sandbox","rules":[]}`)
	if err := os.Mkdir(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	write("assets/game.mjs", `sdk.save.set("round","`+strings.Repeat("x", 65537)+`");`)
	var stdout, stderr bytes.Buffer
	app := &App{Out: output.Printer{Out: &stdout, Err: &stderr}}
	cmd := app.rootCommand()
	cmd.SetArgs([]string{"--config-dir", t.TempDir(), "--json", "game", "check", dir})
	if err := cmd.Execute(); err == nil || !bytes.Contains(stdout.Bytes(), []byte("GAME_SAVE_BUDGET")) {
		t.Fatalf("oversized save accepted: %s, %v", stdout.String(), err)
	}
}
