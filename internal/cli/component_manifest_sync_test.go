package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/api"
	"github.com/hearthroom/cli/internal/component"
	"github.com/hearthroom/cli/internal/game"
	"github.com/hearthroom/cli/internal/output"
)

type cliRoundTrip func(*http.Request) (*http.Response, error)

func (f cliRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type fixtureComponent struct {
	ID       string
	Version  string
	Kind     string
	Dir      string
	Commit   string
	Requires map[string]string
	Files    map[string]string
	Save     int      // save format, 1 when not set
	Needs    []string // sandbox capabilities
}

func (fc fixtureComponent) repo() string {
	if strings.HasPrefix(fc.ID, "community/") {
		return "hearthroom/components-community"
	}
	return "hearthroom/components"
}

func (fc fixtureComponent) manifestBytes(t *testing.T) ([]byte, string) {
	t.Helper()
	paths := make([]string, 0, len(fc.Files))
	for p := range fc.Files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	var files []map[string]any
	for _, p := range paths {
		body := fc.Files[p]
		sum := fmt.Sprintf("%x", sha256.Sum256([]byte(body)))
		files = append(files, map[string]any{"path": p, "bytes": len(body), "sha256": sum})
	}
	reqComponents := fc.Requires
	if reqComponents == nil {
		reqComponents = map[string]string{}
	}
	needs := fc.Needs
	if needs == nil {
		needs = []string{}
	}
	doc := map[string]any{
		"id":      fc.ID,
		"version": fc.Version,
		"kind":    fc.Kind,
		"engine":  "none",
		"title":   map[string]string{"zh-Hant": fc.ID, "en": fc.ID},
		"summary": map[string]string{"zh-Hant": "fixture", "en": "fixture"},
		"rating":  "G",
		"authors": []string{"tester"},
		"license": "MIT",
		"cover":   "media/cover.webp",
		"requires": map[string]any{
			"protocol":     2,
			"capabilities": needs,
			"components":   reqComponents,
		},
		"entry": "dist/index.mjs",
		"provides": map[string]any{
			"commands":  []string{},
			"events":    []string{},
			"contexts":  []string{},
			"tools":     []string{},
			"variables": nil,
		},
		"saveVersion": max(1, fc.Save),
		"agentGuide":  "AGENTS.md",
		"files":       files,
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, '\n')
	return raw, fmt.Sprintf("%x", sha256.Sum256(raw))
}

func newComponentFixtureClient(t *testing.T, fixtures []fixtureComponent) *api.Client {
	t.Helper()
	byIDVersion := map[string]fixtureComponent{}
	latestByID := map[string]fixtureComponent{}
	rawByKey := map[string][]byte{}
	sumByKey := map[string]string{}
	githubFiles := map[string][]byte{}

	for _, fc := range fixtures {
		raw, sum := fc.manifestBytes(t)
		key := fc.ID + "@" + fc.Version
		byIDVersion[key] = fc
		latestByID[fc.ID] = fc
		rawByKey[key] = raw
		sumByKey[key] = sum
		base := "/" + fc.repo() + "/" + fc.Commit + "/"
		githubFiles[base+fc.Dir+"/component.json"] = raw
		for p, body := range fc.Files {
			githubFiles[base+fc.Dir+"/"+p] = []byte(body)
		}
	}

	c := api.New("https://provider.test", "https://site.test", "test", func(context.Context) (string, error) { return "tok", nil })
	c.HTTP = &http.Client{Transport: cliRoundTrip(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host == "raw.githubusercontent.com" {
			if body, ok := githubFiles[req.URL.Path]; ok {
				return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body))}, nil
			}
			return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader("not found"))}, nil
		}
		if req.URL.Host == "site.test" && strings.HasPrefix(req.URL.Path, "/v1/components/") {
			id := strings.TrimPrefix(req.URL.Path, "/v1/components/")
			ver := req.URL.Query().Get("version")
			var fc fixtureComponent
			var ok bool
			if ver != "" {
				fc, ok = byIDVersion[id+"@"+ver]
			} else {
				fc, ok = latestByID[id]
			}
			if !ok {
				return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader(`{"error":"not_found"}`))}, nil
			}
			key := fc.ID + "@" + fc.Version
			entry := map[string]any{
				"id":             fc.ID,
				"version":        fc.Version,
				"source":         "github:" + fc.repo(),
				"directory":      fc.Dir,
				"commit":         fc.Commit,
				"manifestSha256": sumByKey[key],
				"rating":         "G",
				"license":        "MIT",
				"title":          fc.ID,
				"summary":        "fixture",
			}
			body, _ := json.Marshal(entry)
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(body))}, nil
		}
		return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader("unexpected: " + req.URL.String()))}, nil
	})}
	return c
}

func runCLIWithClient(t *testing.T, client *api.Client, cfgDir string, args ...string) (string, string, error) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	app := &App{
		Out:        output.Printer{Out: &stdout, Err: &stderr},
		httpClient: client.HTTP,
	}
	cmd := app.rootCommand()
	full := append([]string{"--config-dir", cfgDir, "--api", "https://provider.test", "--site", "https://site.test"}, args...)
	cmd.SetArgs(full)
	err := cmd.Execute()
	return stdout.String(), stderr.String(), err
}

func TestEmptyFolderToGameCheckPassesWithCLIOnly(t *testing.T) {
	cfg := authTestEnv(t)
	fixtures := []fixtureComponent{
		{
			ID: "official/game-core", Version: "1.0.0", Kind: "core", Dir: "components/game-core",
			Commit: strings.Repeat("1", 40),
			Files: map[string]string{
				"dist/index.mjs":   "export const createGame = () => ({});\n",
				"media/cover.webp": "RIFF\x04\x00\x00\x00WEBP",
				"AGENTS.md":        "# Game Core\n",
			},
		},
		{
			ID: "official/virtual-input", Version: "1.0.0", Kind: "ui", Dir: "components/virtual-input",
			Commit: strings.Repeat("2", 40),
			Files: map[string]string{
				"dist/index.mjs":   "export const createVirtualInput = () => ({});\n",
				"media/cover.webp": "RIFF\x04\x00\x00\x00WEBP",
				"AGENTS.md":        "# Virtual Input\n",
			},
		},
		{
			ID: "official/virtual-input", Version: "1.1.0", Kind: "ui", Dir: "components/virtual-input",
			Commit: strings.Repeat("3", 40),
			Files: map[string]string{
				"dist/index.mjs":   "export const createVirtualInput = () => ({ v: 2 });\n",
				"dist/extra.mjs":   "export const extra = true;\n",
				"media/cover.webp": "RIFF\x04\x00\x00\x00WEBP",
				"AGENTS.md":        "# Virtual Input 1.1\n",
			},
		},
	}
	client := newComponentFixtureClient(t, fixtures)
	cardDir := filepath.Join(t.TempDir(), "my-game")

	// 1. game init from empty path
	if out, stderr, err := runCLIWithClient(t, client, cfg, "game", "init", cardDir, "--engine", "dom"); err != nil {
		t.Fatalf("game init failed: %v\nstdout=%s\nstderr=%s", err, out, stderr)
	}
	// 2. component add -> must auto-update assets/manifest.json and manifest cache
	if out, stderr, err := runCLIWithClient(t, client, cfg, "component", "add", "official/virtual-input@1.0.0", "--dir", cardDir); err != nil {
		t.Fatalf("component add failed: %v\nstdout=%s\nstderr=%s", err, out, stderr)
	}
	// 3. game check passes IMMEDIATELY without running `media manifest` or computing sha256!
	if out, stderr, err := runCLIWithClient(t, client, cfg, "game", "check", cardDir, "--offline"); err != nil {
		t.Fatalf("game check after add failed: %v\nstdout=%s\nstderr=%s", err, out, stderr)
	}
	// 4. component update (1.0.0 -> 1.1.0 which adds dist/extra.mjs) -> must auto-update manifest & cache
	if out, stderr, err := runCLIWithClient(t, client, cfg, "component", "update", "official/virtual-input", "--dir", cardDir); err != nil {
		t.Fatalf("component update failed: %v\nstdout=%s\nstderr=%s", err, out, stderr)
	}
	if out, stderr, err := runCLIWithClient(t, client, cfg, "game", "check", cardDir, "--offline"); err != nil {
		t.Fatalf("game check after update failed: %v\nstdout=%s\nstderr=%s", err, out, stderr)
	}
	assets, err := game.ReadAssets(cardDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := assets.Assets["components/official/virtual-input@1.1.0/dist/extra.mjs"]; !ok {
		t.Fatalf("expected dist/extra.mjs in assets/manifest.json, got keys: %v", assets.Assets)
	}
	// 5. component remove -> must prune assets/manifest.json so game check still passes
	if out, stderr, err := runCLIWithClient(t, client, cfg, "component", "remove", "official/virtual-input", "--dir", cardDir); err != nil {
		t.Fatalf("component remove failed: %v\nstdout=%s\nstderr=%s", err, out, stderr)
	}
	if out, stderr, err := runCLIWithClient(t, client, cfg, "game", "check", cardDir, "--offline"); err != nil {
		t.Fatalf("game check after remove failed: %v\nstdout=%s\nstderr=%s", err, out, stderr)
	}
}

func TestGameCheckAutoHydratesMissingManifestCacheAndRestoreCommand(t *testing.T) {
	cfg := authTestEnv(t)
	fixtures := []fixtureComponent{
		{
			ID: "official/game-core", Version: "1.0.0", Kind: "core", Dir: "components/game-core",
			Commit: strings.Repeat("1", 40),
			Files: map[string]string{
				"dist/index.mjs":   "export const createGame = () => ({});\n",
				"media/cover.webp": "RIFF\x04\x00\x00\x00WEBP",
				"AGENTS.md":        "# Game Core\n",
			},
		},
	}
	client := newComponentFixtureClient(t, fixtures)
	cardDir := filepath.Join(t.TempDir(), "cloned-game")

	if _, _, err := runCLIWithClient(t, client, cfg, "game", "init", cardDir, "--engine", "dom"); err != nil {
		t.Fatal(err)
	}
	// Simulate cloning a repo where .hearthroom/ was gitignored.
	if err := os.RemoveAll(filepath.Join(cardDir, ".hearthroom")); err != nil {
		t.Fatal(err)
	}
	// --offline must fail with COMPONENT_REQUIREMENTS_UNAVAILABLE
	out, _, err := runCLIWithClient(t, client, cfg, "game", "check", cardDir, "--offline", "--json")
	if err == nil || !strings.Contains(out, "COMPONENT_REQUIREMENTS_UNAVAILABLE") {
		t.Fatalf("expected offline check to report missing manifest cache, got err=%v out=%s", err, out)
	}
	// Online game check auto-hydrates .hearthroom/component-manifests/<sha256>.json and passes!
	if out, stderr, err := runCLIWithClient(t, client, cfg, "game", "check", cardDir); err != nil {
		t.Fatalf("game check auto-hydrate failed: %v\nstdout=%s\nstderr=%s", err, out, stderr)
	}
	// Now offline check passes because cache is populated!
	if out, stderr, err := runCLIWithClient(t, client, cfg, "game", "check", cardDir, "--offline"); err != nil {
		t.Fatalf("game check --offline after hydrate failed: %v\nstdout=%s\nstderr=%s", err, out, stderr)
	}

	// Delete .hearthroom/ again and test `hearthroom component restore --source-dir` offline!
	if err := os.RemoveAll(filepath.Join(cardDir, ".hearthroom")); err != nil {
		t.Fatal(err)
	}
	sourceDir := t.TempDir()
	raw, _ := fixtures[0].manifestBytes(t)
	if err := os.MkdirAll(filepath.Join(sourceDir, "components/game-core"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "components/game-core/component.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	// Use a client with failing network to prove --source-dir works completely offline.
	offlineClient := api.New("https://provider.test", "https://site.test", "test", nil)
	offlineClient.HTTP = &http.Client{Transport: cliRoundTrip(func(req *http.Request) (*http.Response, error) {
		return nil, fmt.Errorf("unexpected network call: %s", req.URL)
	})}
	if out, stderr, err := runCLIWithClient(t, offlineClient, cfg, "component", "restore", cardDir, "--source-dir", sourceDir); err != nil {
		t.Fatalf("component restore --source-dir failed: %v\nstdout=%s\nstderr=%s", err, out, stderr)
	}
	lock, err := component.LoadLock(cardDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := component.ReadInstalledManifest(cardDir, lock.Components[0]); err != nil {
		t.Fatalf("manifest not restored: %v", err)
	}
}

func TestComponentAddHydratesPreexistingLockedManifestAndSupportsNoManifestFlag(t *testing.T) {
	cfg := authTestEnv(t)
	fixtures := []fixtureComponent{
		{
			ID: "official/game-core", Version: "1.0.0", Kind: "core", Dir: "components/game-core",
			Commit: strings.Repeat("1", 40),
			Files: map[string]string{
				"dist/index.mjs":   "export const createGame = () => ({});\n",
				"media/cover.webp": "RIFF\x04\x00\x00\x00WEBP",
				"AGENTS.md":        "# Game Core\n",
			},
		},
		{
			ID: "official/virtual-input", Version: "1.0.0", Kind: "ui", Dir: "components/virtual-input",
			Commit: strings.Repeat("2", 40),
			Files: map[string]string{
				"dist/index.mjs":   "export const createVirtualInput = () => ({});\n",
				"media/cover.webp": "RIFF\x04\x00\x00\x00WEBP",
				"AGENTS.md":        "# Virtual Input\n",
			},
		},
	}
	client := newComponentFixtureClient(t, fixtures)
	cardDir := filepath.Join(t.TempDir(), "my-game")
	if _, _, err := runCLIWithClient(t, client, cfg, "game", "init", cardDir, "--engine", "dom"); err != nil {
		t.Fatal(err)
	}
	beforeManifest, err := os.ReadFile(filepath.Join(cardDir, game.AssetFile))
	if err != nil {
		t.Fatal(err)
	}
	// Remove cached manifests for existing game-core
	if err := os.RemoveAll(filepath.Join(cardDir, ".hearthroom", "component-manifests")); err != nil {
		t.Fatal(err)
	}
	// Add virtual-input with --no-manifest: must hydrate game-core cache too, while leaving assets/manifest.json untouched
	if out, stderr, err := runCLIWithClient(t, client, cfg, "component", "add", "official/virtual-input@1.0.0", "--dir", cardDir, "--no-manifest"); err != nil {
		t.Fatalf("component add --no-manifest failed: %v\nstdout=%s\nstderr=%s", err, out, stderr)
	}
	afterManifest, err := os.ReadFile(filepath.Join(cardDir, game.AssetFile))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(beforeManifest, afterManifest) {
		t.Fatal("--no-manifest should not modify assets/manifest.json")
	}
	lock, err := component.LoadLock(cardDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range lock.Components {
		if _, err := component.ReadInstalledManifest(cardDir, item); err != nil {
			t.Fatalf("expected cached manifest for %s: %v", item.ID, err)
		}
	}
}

func TestComponentAddAndUpdatePreserveCustomAssetKeys(t *testing.T) {
	cfg := authTestEnv(t)
	v1Fixtures := []fixtureComponent{
		{
			ID: "official/game-core", Version: "1.0.0", Kind: "core", Dir: "components/game-core",
			Commit: strings.Repeat("1", 40),
			Files: map[string]string{
				"dist/index.mjs":   "export const createGame = () => ({ v: 1 });\n",
				"media/cover.webp": "RIFF\x04\x00\x00\x00WEBP",
				"AGENTS.md":        "# Game Core\n",
			},
		},
		{
			ID: "official/virtual-input", Version: "1.0.0", Kind: "ui", Dir: "components/virtual-input",
			Commit: strings.Repeat("2", 40),
			Files: map[string]string{
				"dist/index.mjs":   "export const createVirtualInput = () => ({});\n",
				"media/cover.webp": "RIFF\x04\x00\x00\x00WEBP",
				"AGENTS.md":        "# Virtual Input\n",
			},
		},
	}
	v2Fixtures := append(append([]fixtureComponent{}, v1Fixtures...), fixtureComponent{
		ID: "official/game-core", Version: "1.1.0", Kind: "core", Dir: "components/game-core",
		Commit: strings.Repeat("4", 40),
		Files: map[string]string{
			"dist/index.mjs":   "export const createGame = () => ({ v: 2 });\n",
			"dist/helper.mjs":  "export const helper = true;\n",
			"media/cover.webp": "RIFF\x04\x00\x00\x00WEBP",
			"AGENTS.md":        "# Game Core 1.1\n",
		},
	})
	clientV1 := newComponentFixtureClient(t, v1Fixtures)
	clientV2 := newComponentFixtureClient(t, v2Fixtures)
	cardDir := filepath.Join(t.TempDir(), "custom-keys")
	if _, _, err := runCLIWithClient(t, clientV1, cfg, "game", "init", cardDir, "--engine", "dom"); err != nil {
		t.Fatal(err)
	}
	assets, err := game.ReadAssets(cardDir)
	if err != nil {
		t.Fatal(err)
	}
	oldKey := "components/official/game-core@1.0.0/dist/index.mjs"
	entry, ok := assets.Assets[oldKey]
	if !ok {
		t.Fatalf("missing %s in assets/manifest.json", oldKey)
	}
	delete(assets.Assets, oldKey)
	entry.Group = "boot"
	assets.Assets["core"] = entry
	if err := game.SaveAssets(cardDir, assets); err != nil {
		t.Fatal(err)
	}

	// Add virtual-input: must keep custom key "core" (group "boot") intact.
	if _, _, err := runCLIWithClient(t, clientV1, cfg, "component", "add", "official/virtual-input@1.0.0", "--dir", cardDir); err != nil {
		t.Fatal(err)
	}
	// Update game-core 1.0.0 -> 1.1.0: must update custom key "core" AND add dist/helper.mjs.
	if _, _, err := runCLIWithClient(t, clientV2, cfg, "component", "update", "official/game-core", "--dir", cardDir); err != nil {
		t.Fatal(err)
	}
	updated, err := game.ReadAssets(cardDir)
	if err != nil {
		t.Fatal(err)
	}
	coreAsset, ok := updated.Assets["core"]
	if !ok || coreAsset.Group != "boot" || coreAsset.Path != "components/official/game-core@1.1.0/dist/index.mjs" {
		t.Fatalf("custom key 'core' not preserved/updated: %+v", coreAsset)
	}
	if _, ok := updated.Assets["components/official/game-core@1.1.0/dist/helper.mjs"]; !ok {
		t.Fatalf("expected new file dist/helper.mjs in assets/manifest.json")
	}
	if out, stderr, err := runCLIWithClient(t, clientV2, cfg, "game", "check", cardDir, "--offline"); err != nil {
		t.Fatalf("game check failed: %v\n%s\n%s", err, out, stderr)
	}
}

func TestComponentAddSwitchesSourceAndAsksAboutSaves(t *testing.T) {
	cfg := authTestEnv(t)
	core := func(id, version, digit string, save int) fixtureComponent {
		return fixtureComponent{ID: id, Version: version, Kind: "core", Dir: "components/game-core", Commit: strings.Repeat(digit, 40), Save: save,
			Files: map[string]string{"dist/index.mjs": "export const v = '" + version + "';\n", "media/cover.webp": "RIFF\x04\x00\x00\x00WEBP", "AGENTS.md": "# Core\n"}}
	}
	client := newComponentFixtureClient(t, []fixtureComponent{core("official/game-core", "1.0.0", "1", 1), core("community/game-core", "1.1.0", "2", 1), core("community/game-core", "2.0.0", "3", 2)})
	dir := filepath.Join(t.TempDir(), "card")
	run := func(args ...string) (string, error) {
		out, _, err := runCLIWithClient(t, client, cfg, append(args, "--dir", dir)...)
		return out, err
	}
	if _, _, err := runCLIWithClient(t, client, cfg, "game", "init", dir, "--engine", "dom"); err != nil {
		t.Fatal(err)
	}
	locked := func() string {
		raw, err := os.ReadFile(filepath.Join(dir, "hearthroom.lock.json"))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	before := locked()
	if _, err := run("component", "add", "community/game-core"); err == nil || !strings.Contains(err.Error(), "save format 1 → 2") || locked() != before {
		t.Fatalf("the save format changed without asking: %v", err)
	}
	out, err := run("component", "add", "community/game-core@1.1.0")
	if err != nil || !strings.Contains(out, "official/game-core@1.0.0 → community/game-core@1.1.0") {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, err := run("component", "update"); err == nil || !strings.Contains(err.Error(), "--accept-save-format") {
		t.Fatalf("update: %v", err)
	}
	if _, err := run("component", "update", "--accept-save-format"); err != nil || !strings.Contains(locked(), "community/game-core@2.0.0") || strings.Contains(locked(), "official/game-core") {
		t.Fatalf("update after accepting: %v\n%s", err, locked())
	}
}

func TestComponentGuideIncludesStreamlinedVerifyAndRepushGuidance(t *testing.T) {
	cfg := authTestEnv(t)
	sourceDir := t.TempDir()
	out, _, err := runCLI(t, "--config-dir", cfg, "component", "guide", "turtle-soup", "--offline", "--source-dir", sourceDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"component restore",
		"hearthroom game check my-game",
		"hearthroom game preview my-game",
		"--to <roleId>",
		"media.folder",
		`"contexts": []`,
		"game.promoImages",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("component guide missing %q:\n%s", want, out)
		}
	}
}

func TestComponentUpdateEnforcesSiblingDepsAfterCacheWipeAndHonorsNoManifest(t *testing.T) {
	cfg := authTestEnv(t)
	baseFixtures := []fixtureComponent{
		{
			ID: "official/game-core", Version: "1.0.0", Kind: "core", Dir: "components/game-core",
			Commit: strings.Repeat("1", 40),
			Files: map[string]string{
				"dist/index.mjs":   "export const createGame = () => ({ v: 1 });\n",
				"media/cover.webp": "RIFF\x04\x00\x00\x00WEBP",
				"AGENTS.md":        "# Core\n",
			},
		},
		{
			ID: "official/virtual-input", Version: "1.0.0", Kind: "ui", Dir: "components/virtual-input",
			Commit:   strings.Repeat("2", 40),
			Requires: map[string]string{"official/game-core": "^1.0.0"},
			Files: map[string]string{
				"dist/index.mjs":   "export const createVirtualInput = () => ({});\n",
				"media/cover.webp": "RIFF\x04\x00\x00\x00WEBP",
				"AGENTS.md":        "# Input\n",
			},
		},
	}
	v2Breaking := append(append([]fixtureComponent{}, baseFixtures...), fixtureComponent{
		ID: "official/game-core", Version: "2.0.0", Kind: "core", Dir: "components/game-core",
		Commit: strings.Repeat("5", 40),
		Files: map[string]string{
			"dist/index.mjs":   "export const createGame = () => ({ v: 2 });\n",
			"media/cover.webp": "RIFF\x04\x00\x00\x00WEBP",
			"AGENTS.md":        "# Core 2\n",
		},
	})
	v1Minor := append(append([]fixtureComponent{}, baseFixtures...), fixtureComponent{
		ID: "official/game-core", Version: "1.1.0", Kind: "core", Dir: "components/game-core",
		Commit: strings.Repeat("6", 40),
		Files: map[string]string{
			"dist/index.mjs":   "export const createGame = () => ({ v: 11 });\n",
			"media/cover.webp": "RIFF\x04\x00\x00\x00WEBP",
			"AGENTS.md":        "# Core 1.1\n",
		},
	})

	clientBase := newComponentFixtureClient(t, baseFixtures)
	clientBreaking := newComponentFixtureClient(t, v2Breaking)
	clientMinor := newComponentFixtureClient(t, v1Minor)

	cardDir := filepath.Join(t.TempDir(), "deps-and-no-manifest")
	if _, _, err := runCLIWithClient(t, clientBase, cfg, "game", "init", cardDir, "--engine", "dom"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runCLIWithClient(t, clientBase, cfg, "component", "add", "official/virtual-input@1.0.0", "--dir", cardDir); err != nil {
		t.Fatal(err)
	}
	// Wipe manifest cache to simulate a cloned folder.
	if err := os.RemoveAll(filepath.Join(cardDir, ".hearthroom", "component-manifests")); err != nil {
		t.Fatal(err)
	}
	// Updating game-core to incompatible 2.0.0 must be rejected because virtual-input requires ^1.0.0.
	if _, _, err := runCLIWithClient(t, clientBreaking, cfg, "component", "update", "official/game-core", "--dir", cardDir); err == nil || !strings.Contains(err.Error(), "requires") {
		t.Fatalf("expected dependency constraint error on incompatible major update, got: %v", err)
	}

	// Updating game-core to compatible 1.1.0 with --no-manifest must leave assets/manifest.json untouched.
	beforeManifest, err := os.ReadFile(filepath.Join(cardDir, game.AssetFile))
	if err != nil {
		t.Fatal(err)
	}
	if out, stderr, err := runCLIWithClient(t, clientMinor, cfg, "component", "update", "official/game-core", "--dir", cardDir, "--no-manifest"); err != nil {
		t.Fatalf("compatible update with --no-manifest failed: %v\n%s\n%s", err, out, stderr)
	}
	afterManifest, err := os.ReadFile(filepath.Join(cardDir, game.AssetFile))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(beforeManifest, afterManifest) {
		t.Fatal("component update --no-manifest modified assets/manifest.json")
	}
}

func TestComponentRestoreSingleMissingFileCLIOffline(t *testing.T) {
	cfg := authTestEnv(t)
	fixtures := []fixtureComponent{
		{
			ID: "official/game-core", Version: "1.0.0", Kind: "core", Dir: "components/game-core",
			Commit: strings.Repeat("1", 40),
			Files: map[string]string{
				"dist/index.mjs":   "export const createGame = () => ({});\n",
				"media/cover.webp": "RIFF\x04\x00\x00\x00WEBP",
				"AGENTS.md":        "# Core\n",
			},
		},
		{
			ID: "official/virtual-input", Version: "1.0.0", Kind: "ui", Dir: "components/virtual-input",
			Commit: strings.Repeat("2", 40),
			Files: map[string]string{
				"dist/index.mjs":   "export const createVirtualInput = () => ({});\n",
				"media/cover.webp": "RIFF\x04\x00\x00\x00WEBP",
				"AGENTS.md":        "# Input\n",
			},
		},
	}
	client := newComponentFixtureClient(t, fixtures)
	cardDir := filepath.Join(t.TempDir(), "single-file-restore")
	if _, _, err := runCLIWithClient(t, client, cfg, "game", "init", cardDir, "--engine", "dom"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runCLIWithClient(t, client, cfg, "component", "add", "official/virtual-input@1.0.0", "--dir", cardDir); err != nil {
		t.Fatal(err)
	}

	// Build local source mirror for offline restore.
	sourceDir := t.TempDir()
	for _, fc := range fixtures {
		raw, _ := fc.manifestBytes(t)
		base := filepath.Join(sourceDir, filepath.FromSlash(fc.Dir))
		if err := os.MkdirAll(base, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(base, "component.json"), raw, 0o644); err != nil {
			t.Fatal(err)
		}
		for rel, body := range fc.Files {
			dst := filepath.Join(base, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(dst, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}

	// Reproduce QA observation: delete ONLY dist/index.mjs inside existing component dir.
	target := filepath.Join(cardDir, "assets/components/official/virtual-input@1.0.0/dist/index.mjs")
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	offlineClient := api.New("https://provider.test", "https://site.test", "test", nil)
	offlineClient.HTTP = &http.Client{Transport: cliRoundTrip(func(req *http.Request) (*http.Response, error) {
		return nil, fmt.Errorf("unexpected network call: %s", req.URL)
	})}

	out, stderr, err := runCLIWithClient(t, offlineClient, cfg, "component", "restore", cardDir, "--offline", "--source-dir", sourceDir)
	if err != nil {
		t.Fatalf("component restore failed for single missing file: %v\nstdout=%s\nstderr=%s", err, out, stderr)
	}
	if !strings.Contains(out, "Restored 1 component(s)") {
		t.Fatalf("unexpected restore output: %s", out)
	}
	if out, stderr, err := runCLIWithClient(t, offlineClient, cfg, "game", "check", cardDir, "--offline"); err != nil {
		t.Fatalf("game check after single-file restore failed: %v\nstdout=%s\nstderr=%s", err, out, stderr)
	}
}

// A component that needs multiplayer rooms installs and passes game check; a capability the sandbox
// does not have is still reported.
func TestGameCheckKnowsMultiplayerRooms(t *testing.T) {
	cfg := authTestEnv(t)
	files := map[string]string{
		"dist/index.mjs":   "export const open = () => ({});\n",
		"media/cover.webp": "RIFF\x04\x00\x00\x00WEBP",
		"AGENTS.md":        "# Guide\n",
	}
	client := newComponentFixtureClient(t, []fixtureComponent{
		{ID: "official/game-core", Version: "1.0.0", Kind: "core", Dir: "components/game-core", Commit: strings.Repeat("1", 40), Files: files},
		{ID: "community/room-chat", Version: "1.0.0", Kind: "library", Dir: "components/room-chat", Commit: strings.Repeat("2", 40), Files: files, Needs: []string{"rooms"}},
		{ID: "community/teleport", Version: "1.0.0", Kind: "library", Dir: "components/teleport", Commit: strings.Repeat("3", 40), Files: files, Needs: []string{"teleport"}},
	})
	cardDir := filepath.Join(t.TempDir(), "rooms")
	run := func(args ...string) (string, error) {
		out, stderr, err := runCLIWithClient(t, client, cfg, args...)
		return out + stderr, err
	}
	if out, err := run("game", "init", cardDir, "--engine", "dom"); err != nil {
		t.Fatalf("game init: %v\n%s", err, out)
	}
	if out, err := run("component", "add", "community/room-chat@1.0.0", "--dir", cardDir); err != nil {
		t.Fatalf("component add: %v\n%s", err, out)
	}
	if out, err := run("game", "check", cardDir, "--offline"); err != nil {
		t.Fatalf("game check refused a component that needs rooms: %v\n%s", err, out)
	}
	if out, err := run("component", "add", "community/teleport@1.0.0", "--dir", cardDir); err == nil {
		out, err = run("game", "check", cardDir, "--offline")
		if err == nil || !strings.Contains(out, "COMPONENT_CAPABILITY") {
			t.Fatalf("game check let an unknown capability through: %v\n%s", err, out)
		}
	} else if !strings.Contains(out+err.Error(), "teleport") {
		t.Fatalf("component add: %v\n%s", err, out)
	}
}
