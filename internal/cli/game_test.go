package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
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

func TestReviewGameCommandIsGone(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	srv, got := reviewAIServer(t, 200, `{}`)
	out, _, _ := runCLI(t, reviewAIArgs(srv, cfg, "review", "game", "queue")...)
	if strings.Contains(out, "\n  game ") {
		t.Fatalf("review game should no longer exist: game submissions are decided with the card\n%s", out)
	}
	if len(*got) != 0 {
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
	// One byte over the 1 MiB value limit once the quotes are counted.
	write("assets/game.mjs", `sdk.save.set("round","`+strings.Repeat("x", 1048575)+`");`)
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

func TestEngineGodotGitHubSetupAndMissingFile(t *testing.T) {
	cfg := authTestEnv(t)
	client := newComponentFixtureClient(t, starterFixtures())
	dir := filepath.Join(t.TempDir(), "my-game")
	if _, _, err := runCLIWithClient(t, client, cfg, "game", "init", dir, "--engine", "godot", "--hosting", "github", "--repo", "example/my-game", "--ref", "main", "--root", "assets"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "card.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "assets/sky.hdr"), engineHDR)
	if _, _, err = runCLIWithClient(t, client, cfg, "media", "manifest", dir); err != nil {
		t.Fatal(err)
	}
	out, _, err := runCLIWithClient(t, client, cfg, "game", "check", dir, "--offline", "--json")
	if err != nil || !strings.Contains(out, "sky.hdr") {
		t.Fatalf("check %s %v", out, err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("changed card fields")
	}
	writeFile(t, filepath.Join(dir, "definition.md"), "Use assets/.hidden/world.glb")
	out, _, err = runCLIWithClient(t, client, cfg, "game", "check", dir, "--offline", "--json")
	if err == nil || !strings.Contains(out, "world.glb") {
		t.Fatalf("missing reference accepted: %s", out)
	}
}
