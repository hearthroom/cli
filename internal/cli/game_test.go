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
	"github.com/hearthroom/cli/internal/card"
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
		write("card.json", `{"formatVersion":1,"name":"Pier fixture","game":{"engine":"dom","tags":`+tags+`}}`)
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
	write("card.json", `{"formatVersion":1,"name":"Save fixture","game":{"engine":"dom","tags":[19]}}`)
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

func TestGameCheckDeclarationOnly(t *testing.T) {
	for _, mode := range []string{"classic", "", "immersive", "sandbox"} {
		t.Run("page="+mode, func(t *testing.T) {
			cfg := authTestEnv(t)
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "definition.md"), "A story")
			if mode != "" {
				writeFile(t, filepath.Join(dir, "rules.json"), `{"pageMode":"`+mode+`","rules":[]}`)
			}
			check := func(tags, images string, codes ...string) {
				t.Helper()
				writeFile(t, filepath.Join(dir, "card.json"), `{"formatVersion":1,"name":"Story","game":{"engine":"none","tags":`+tags+images+`}}`)
				out, _, err := runCLI(t, "--config-dir", cfg, "game", "check", dir, "--json")
				var result struct {
					OK       bool
					Findings []struct{ Code string }
				}
				if json.Unmarshal([]byte(out), &result) != nil || result.OK != (len(codes) == 0) || (err == nil) != result.OK || len(result.Findings) != len(codes) {
					t.Fatalf("expected %v: %s %v", codes, out, err)
				}
				for i, code := range codes {
					if result.Findings[i].Code != code {
						t.Fatalf("expected %v: %s", codes, out)
					}
				}
			}
			check("[19]", "")
			check("[19]", `,"howToPlay":"Old instructions"`)
			check("[19]", `,"unknownField":true`, "GAME_SCHEMA")
			check("[99999999]", `,"promoImages":["missing.png"]`, "GAME_TAG_UNKNOWN", "GAME_IMAGE_INVALID")
			writeFile(t, filepath.Join(dir, "hearthroom.lock.json"), "broken")
			if err := os.Mkdir(filepath.Join(dir, "assets"), 0o755); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(dir, "assets", "game.mjs"), `fetch("https://other.example.test/path")`)
			if mode == "sandbox" {
				check("[19]", "", "COMPONENT_LOCK_INVALID", "GAME_SANDBOX_HOST")
			} else {
				check("[19]", "")
			}
		})
	}
}

func TestSubmitClassicGame(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	site := &ratingSite{}
	srv := site.server(t)
	dir := ratingFolder(t, card.State{Target: "owned", RoleID: "role-1"})
	f, err := card.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	f.Rules = &card.Rules{PageMode: "classic", Rules: []card.DisplayRule{}}
	f.Manifest.Extra = map[string]any{"game": map[string]any{"engine": "none", "tags": []int{19}}}
	if err = f.Save(); err != nil {
		t.Fatal(err)
	}
	if err = card.WriteRating(dir, &card.Rating{Answers: card.RatingAnswers{Version: 1, Other: "other.none"}}); err != nil {
		t.Fatal(err)
	}
	out, _, err := runCLI(t, "card", "submit", dir, "--api", srv.URL, "--site", srv.URL, "--config-dir", cfg, "--json")
	if err != nil || len(site.submits) != 1 || !strings.Contains(out, `"submissionStatus": "pending"`) {
		t.Fatalf("submit: %s %v", out, err)
	}
}

func TestReviewGameOmitsLegacyInstructions(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	srv, _ := reviewAIServer(t, 200, `{"items":[{"cardId":"100001","generation":"g1","howToPlay":"Old instructions"}]}`)
	for _, args := range [][]string{{"review", "game", "queue"}, {"review", "game", "show", "100001"}} {
		out, _, err := runCLI(t, reviewAIArgs(srv, cfg, args...)...)
		if err != nil || strings.Contains(out, "howToPlay") || strings.Contains(out, "Old instructions") || !strings.Contains(out, "g1") {
			t.Fatalf("unexpected game review output: %s %v", out, err)
		}
	}
}
