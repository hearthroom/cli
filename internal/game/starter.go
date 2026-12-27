package game

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/hearthroom/cli/internal/card"
	"github.com/hearthroom/cli/internal/component"
)

//go:embed starter/counter.mjs
var counter []byte

//go:embed starter/launch.mjs
var launch string

//go:embed starter/starter.preset.json
var starterPreset string

//go:embed starter/replay.mjs
var replayScript []byte

const launchMarker = "⟦hearthroom-game-launch⟧"

type StarterOptions struct {
	Engine   string
	Template string
	Language string
	Hosting  component.Hosting
}

func Init(ctx context.Context, catalog component.Catalog, dir string, opts StarterOptions) error {
	if opts.Template != "" && opts.Template != "counter" {
		return fmt.Errorf("unknown template %q; use counter", opts.Template)
	}
	if err := card.CheckLanguage(opts.Language); err != nil {
		return err
	}
	if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("game init needs a new directory: %s", dir)
	}
	refs := []string{"official/game-core"}
	switch opts.Engine {
	case "dom":
	case "phaser", "three", "godot":
		refs = append(refs, "official/engine-"+opts.Engine)
	default:
		return fmt.Errorf("select --engine dom, phaser, three or godot")
	}
	lock, packages, err := catalog.Plan(ctx, component.EmptyLock(), refs, false)
	if err != nil {
		return err
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(abs), ".hearthroom-game-init-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	f, err := card.Init(stage, filepath.Base(abs), opts.Language)
	if err != nil {
		return err
	}
	lock.Hosting = opts.Hosting
	if err := component.Install(stage, lock, packages); err != nil {
		return err
	}
	files := map[string]string{"engine": opts.Engine, "definition": "game/definition.mjs"}
	for _, pack := range packages {
		entry := strings.TrimPrefix(path.Join(pack.Lock.Dir, pack.Manifest.Entry), "assets/")
		switch pack.Lock.ID {
		case "official/game-core":
			files["core"] = entry
		case "official/engine-" + opts.Engine:
			files["adapter"] = entry
			if opts.Engine == "phaser" {
				for _, file := range pack.Lock.Files {
					if path.Base(file.Path) == "phaser.esm.min.js" {
						files["phaser"] = strings.TrimPrefix(path.Join(pack.Lock.Dir, file.Path), "assets/")
					}
				}
			}
		}
	}
	if files["core"] == "" || opts.Engine != "dom" && files["adapter"] == "" || opts.Engine == "phaser" && files["phaser"] == "" {
		return errors.New("the selected component versions do not contain the starter's required entries")
	}
	config, err := json.Marshal(files)
	if err != nil {
		return err
	}
	script := strings.Replace(launch, "/*hr:starter*/{}/*/hr:starter*/", string(config), 1)
	if err := os.MkdirAll(filepath.Join(stage, "assets/game"), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(stage, "assets/game/definition.mjs"), counter, 0o644); err != nil {
		return err
	}
	f.Welcome = launchMarker
	f.WelcomePresent = true
	f.Definition = "A compact token-collecting game. Collect five tokens to complete a round."
	f.Manifest.Tags = []string{"遊戲"}
	f.Manifest.Tools = json.RawMessage(`[{"name":"collect","description":"Collect one token in the current round.","schema":{"type":"object","additionalProperties":false}}]`)
	if err := os.MkdirAll(filepath.Join(stage, "contexts"), 0o755); err != nil {
		return err
	}
	contextFiles := map[string]string{
		"starter.json":        `{"id":"starter","name":"Game starter","preset":"contexts/starter.preset.json","history":"none","assembly":"platform","playerLore":"deny","playerPersona":"omit","tools":["collect"]}`,
		"starter.preset.json": starterPreset,
	}
	for name, data := range contextFiles {
		if err := os.WriteFile(filepath.Join(stage, "contexts", name), []byte(strings.TrimSpace(data)+"\n"), 0o644); err != nil {
			return err
		}
	}
	f.Manifest.Extra = map[string]any{
		"game":    Declaration{Engine: opts.Engine, Tags: []int{19}},
		"hosting": opts.Hosting,
	}
	f.Variables = &card.Variables{Convention: "plain", Data: json.RawMessage(`{"round":0}`)}
	f.Rules = &card.Rules{PageMode: "sandbox", CardFormat: "tavern", MountLayer: "over", Rules: []card.DisplayRule{
		{ID: "game-launch", Name: "Launch game", Find: launchMarker, Enabled: true, Replace: "<script type=\"module\">\n" + script + "</script>"},
	}}
	if err := f.Save(); err != nil {
		return err
	}
	manifest, err := Manifest(stage)
	if err != nil {
		return err
	}
	if err := SaveAssets(stage, manifest); err != nil {
		return err
	}
	created, err := card.Load(stage)
	if err != nil {
		return err
	}
	if _, findings := Check(created, true); len(findings) != 0 {
		return findings[0]
	}
	guideFile, err := os.OpenFile(filepath.Join(stage, card.AgentsFile), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return err
	}
	_, err = guideFile.WriteString("\n## Game starter\n\nUpdate the card topic tags and game.tags in card.json.\nThe default game type is Action (19). Select 1–20 IDs from the pinned game tag catalog that describe your game.\nThe game definition is assets/game/definition.mjs. Edit it, run hearthroom media manifest, then run hearthroom game check.\n")
	if err := errors.Join(err, guideFile.Close()); err != nil {
		return err
	}
	if _, err := os.Lstat(abs); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("the game directory was created during setup: %s", dir)
	}
	return os.Rename(stage, abs)
}

type ReplayResult struct {
	Hash       string `json:"hash"`
	Turns      int    `json:"turns"`
	StateBytes int    `json:"stateBytes"`
}

func Replay(ctx context.Context, dir, log, replies string) (ReplayResult, error) {
	return ReplayWithTrace(ctx, dir, log, replies, "", nil)
}

// ReplayWithTrace keeps the established game test result separate from the
// optional projection, even when the command uses --json.
func ReplayWithTrace(ctx context.Context, dir, log, replies, trace string, paths []string) (ReplayResult, error) {
	var result ReplayResult
	fields := ""
	if trace == "" && len(paths) > 0 {
		return result, errors.New("--trace-value requires --trace")
	}
	if trace != "" {
		if _, err := os.Lstat(trace); !errors.Is(err, os.ErrNotExist) {
			return result, errors.New("trace_create: choose a new trace file")
		}
		selected := append([]string{}, paths...)
		for _, p := range selected {
			if p == "" || !pointer.MatchString(p) {
				return result, errors.New("--trace-value needs a JSON pointer such as /stats/score")
			}
		}
		slices.Sort(selected)
		encoded, _ := json.Marshal(slices.Compact(selected))
		fields = string(encoded)
	}

	lock, err := component.LoadLock(dir)
	if err != nil {
		return result, err
	}
	if err := component.VerifyLock(dir, lock); err != nil {
		return result, err
	}
	core := ""
	for _, item := range lock.Components {
		if item.ID == "official/game-core" || item.ID == "community/game-core" {
			core = path.Join(item.Dir, "dist/index.mjs")
		}
	}
	if core == "" {
		return result, errors.New("install official/game-core (or community/game-core) before running game test")
	}
	cmd := exec.CommandContext(ctx, "node", "--input-type=module", "-", dir, core, log, replies, fields)
	cmd.Stdin = bytes.NewReader(replayScript)
	cmd.Stderr = io.Discard
	raw, err := cmd.Output()
	if err != nil {
		return result, fmt.Errorf("game test requires Node.js: %w", err)
	}
	var response struct {
		ReplayResult
		Diagnostic string          `json:"diagnostic"`
		Trace      json.RawMessage `json:"trace"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return result, errors.New("invalid game test output: check the definition for writes to stdout")
	}
	if response.Diagnostic != "" {
		return result, errors.New(response.Diagnostic)
	}
	if trace != "" {
		if err := writeTrace(trace, response.Trace); err != nil {
			return result, err
		}
	}
	return response.ReplayResult, nil
}
