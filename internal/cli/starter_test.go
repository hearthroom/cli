package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/card"
	"github.com/hearthroom/cli/internal/preset"
)

func starterFixtures() []fixtureComponent {
	out := []fixtureComponent{}
	for i, id := range []string{"game-core", "engine-phaser", "engine-three", "engine-godot"} {
		kind := "engine-adapter"
		if id == "game-core" {
			kind = "core"
		}
		files := map[string]string{
			"dist/index.mjs":   "export const createGame = () => ({});\n",
			"media/cover.webp": "RIFF\x04\x00\x00\x00WEBP",
			"AGENTS.md":        "# " + id + "\n",
		}
		if id == "engine-phaser" {
			files["dist/phaser.esm.min.js"] = "export default {};\n"
		}
		out = append(out, fixtureComponent{ID: "official/" + id, Version: "1.0.0", Kind: kind, Dir: "components/" + id,
			Commit: strings.Repeat(string(rune('1'+i)), 40), Files: files})
	}
	return out
}

// A new card can be pushed as it is: the platform compiles the preset of every
// context it declares and refuses the card when one is incomplete.
func TestNewCardsDeclareCompletePresets(t *testing.T) {
	cfg := authTestEnv(t)
	client := newComponentFixtureClient(t, starterFixtures())
	for name, args := range map[string][]string{
		"card":   {"card", "init", "DIR", "--language", "en"},
		"dom":    {"game", "init", "DIR", "--engine", "dom"},
		"phaser": {"game", "init", "DIR", "--engine", "phaser"},
		"three":  {"game", "init", "DIR", "--engine", "three"},
		"godot":  {"game", "init", "DIR", "--engine", "godot"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "new-card")
			args[2] = dir
			if out, stderr, err := runCLIWithClient(t, client, cfg, args...); err != nil {
				t.Fatalf("%v\nstdout=%s\nstderr=%s", err, out, stderr)
			}
			f, err := card.Load(dir)
			if err != nil {
				t.Fatal(err)
			}
			if name != "card" && len(f.Contexts) == 0 {
				t.Fatal("the game starter declares no context")
			}
			for _, raw := range f.Contexts {
				var declaration struct {
					ID     string          `json:"id"`
					Preset json.RawMessage `json:"preset"`
				}
				if err := json.Unmarshal(raw, &declaration); err != nil {
					t.Fatal(err)
				}
				report, err := preset.CheckDocument(declaration.Preset)
				if err != nil || len(report.Warnings) != 0 {
					t.Errorf("context %s: %v %v", declaration.ID, err, report.Warnings)
				}
			}
			if name != "card" {
				if out, _, err := runCLIWithClient(t, client, cfg, "game", "check", dir, "--offline"); err != nil {
					t.Errorf("game check: %v\n%s", err, out)
				}
			}
		})
	}
}

// Cards made from the starter of 0.13.43 and earlier hold an empty preset.
func TestGameCheckExplainsIncompleteContextPreset(t *testing.T) {
	cfg := authTestEnv(t)
	client := newComponentFixtureClient(t, starterFixtures())
	dir := filepath.Join(t.TempDir(), "old-game")
	if _, _, err := runCLIWithClient(t, client, cfg, "game", "init", dir, "--engine", "dom"); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "contexts", "starter.preset.json")
	for name, tc := range map[string]struct {
		preset string
		want   []string
	}{
		"old starter": {`{"schemaVersion":"hearthroom.st-preset.v1","st":{"prompts":[],"prompt_order":[]},"selection":{"profileId":0}}`,
			[]string{"prompt_order", `"character_id":0`, `"prompts"`}},
		"other profile": {`{"schemaVersion":"hearthroom.st-preset.v1","st":{"prompts":[],"prompt_order":[{"character_id":1,"order":[]}]},"selection":{"profileId":0}}`,
			[]string{"selection.profileId", "[1]"}},
		"not a document": {`{"prompts":[],"prompt_order":[{"character_id":0,"order":[]}]}`,
			[]string{"schemaVersion", "hearthroom.st-preset.v1"}},
	} {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(file, []byte(tc.preset), 0o644); err != nil {
				t.Fatal(err)
			}
			out, _, err := runCLIWithClient(t, client, cfg, "game", "check", dir, "--offline")
			if err == nil {
				t.Fatalf("accepted: %s", out)
			}
			for _, want := range append(tc.want, "contexts/starter.preset.json", "CONTEXT_PRESET") {
				if !strings.Contains(out, want) {
					t.Errorf("%q lacks %q", out, want)
				}
			}
		})
	}
	// The document the first message suggests passes.
	example := `{"schemaVersion":"hearthroom.st-preset.v1","st":` + preset.MinimalExample + `,"selection":{"profileId":0}}`
	if err := os.WriteFile(file, []byte(example), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, _, err := runCLIWithClient(t, client, cfg, "game", "check", dir, "--offline"); err != nil {
		t.Fatalf("the suggested preset is refused: %v\n%s", err, out)
	}
}
