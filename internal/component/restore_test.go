package component

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func makeTestManifest(t *testing.T, id, version string, files map[string]string) ([]byte, Locked) {
	t.Helper()
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	var manifestFiles []map[string]any
	var lockFiles []LockFileEntry
	for _, p := range paths {
		content := files[p]
		sum := fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
		manifestFiles = append(manifestFiles, map[string]any{
			"path":   p,
			"bytes":  len(content),
			"sha256": sum,
		})
		lockFiles = append(lockFiles, LockFileEntry{Path: p, SHA256: sum})
	}
	doc := map[string]any{
		"id":      id,
		"version": version,
		"kind":    "library",
		"engine":  "none",
		"title":   map[string]string{"zh-Hant": "測試組件", "en": "Test Component"},
		"summary": map[string]string{"zh-Hant": "測試用", "en": "For testing"},
		"rating":  "G",
		"authors": []string{"tester"},
		"license": "MIT",
		"cover":   "media/cover.webp",
		"requires": map[string]any{
			"protocol":     1,
			"capabilities": []string{},
			"components":   map[string]string{},
		},
		"entry": "dist/index.mjs",
		"provides": map[string]any{
			"commands":  []string{},
			"events":    []string{},
			"contexts":  []string{},
			"tools":     []string{},
			"variables": nil,
		},
		"saveVersion": 1,
		"agentGuide":  "AGENTS.md",
		"files":       manifestFiles,
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, '\n')
	sum := fmt.Sprintf("%x", sha256.Sum256(raw))
	return raw, Locked{
		ID:             id,
		Version:        version,
		Source:         "github:hearthroom/components",
		Commit:         strings.Repeat("a", 40),
		ManifestSHA256: sum,
		Dir:            "assets/components/" + id + "@" + version,
		Files:          lockFiles,
	}
}

func TestEnsureManifestCachesFromGitHubFastPathAndFallback(t *testing.T) {
	coreRaw, coreLock := makeTestManifest(t, "official/game-core", "1.0.0", map[string]string{
		"dist/index.mjs":   "export const core = 1;\n",
		"media/cover.webp": "RIFF\x04\x00\x00\x00WEBP",
		"AGENTS.md":        "# Core\n",
	})
	customRaw, customLock := makeTestManifest(t, "official/custom-ui", "1.0.0", map[string]string{
		"dist/index.mjs":   "export const ui = 1;\n",
		"media/cover.webp": "RIFF\x04\x00\x00\x00WEBP",
		"AGENTS.md":        "# UI\n",
	})
	sourceRaw := []byte(`{"protocol":1,"name":"official","owner":"hearthroom","contact":"https://github.com/hearthroom/components/issues","license":"MIT","title":{"zh-Hant":"官方","en":"Official"},"components":["components/game-core","packages/custom-ui"]}`)

	var hits []string
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		hits = append(hits, req.URL.Path)
		status := 404
		var body []byte
		switch req.URL.Path {
		case "/hearthroom/components/" + coreLock.Commit + "/components/game-core/component.json":
			status, body = 200, coreRaw
		case "/hearthroom/components/" + customLock.Commit + "/hearthroom-source.json":
			status, body = 200, sourceRaw
		case "/hearthroom/components/" + customLock.Commit + "/packages/custom-ui/component.json":
			status, body = 200, customRaw
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
	})}

	dir := t.TempDir()
	lock := EmptyLock()
	lock.Set([]Locked{coreLock, customLock})

	catalog := Catalog{GitHub: GitHub{HTTP: client}}
	hydrated, err := catalog.EnsureManifestCaches(context.Background(), dir, lock, RestoreOptions{})
	if err != nil {
		t.Fatalf("EnsureManifestCaches: %v", err)
	}
	if hydrated != 2 {
		t.Fatalf("hydrated = %d, want 2", hydrated)
	}
	for _, item := range lock.Components {
		m, err := ReadInstalledManifest(dir, item)
		if err != nil {
			t.Fatalf("ReadInstalledManifest(%s): %v", item.ID, err)
		}
		if m.ID != item.ID || m.Version != item.Version {
			t.Fatalf("manifest mismatch: %+v", m)
		}
	}

	// Second call must make zero HTTP requests.
	hitsBefore := len(hits)
	hydrated2, err := catalog.EnsureManifestCaches(context.Background(), dir, lock, RestoreOptions{})
	if err != nil || hydrated2 != 0 || len(hits) != hitsBefore {
		t.Fatalf("second call: hydrated=%d err=%v newHits=%d", hydrated2, err, len(hits)-hitsBefore)
	}
}

func TestEnsureManifestCachesFromLocalSourceDirAndGitCommit(t *testing.T) {
	sourceDir := t.TempDir()
	writeFile := func(rel string, data []byte) {
		t.Helper()
		full := filepath.Join(sourceDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", sourceDir}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}

	git("init")
	git("config", "user.name", "Tester")
	git("config", "user.email", "tester@example.com")

	v1Raw, v1Lock := makeTestManifest(t, "official/game-core", "1.0.0", map[string]string{
		"dist/index.mjs":   "export const v = 1;\n",
		"media/cover.webp": "RIFF\x04\x00\x00\x00WEBP",
		"AGENTS.md":        "# Core\n",
	})
	writeFile("components/game-core/component.json", v1Raw)
	git("add", ".")
	git("commit", "-m", "v1")
	v1Commit := git("rev-parse", "HEAD")
	v1Lock.Commit = v1Commit

	// Working tree advances to v2, while lock still pins v1Commit.
	v2Raw, _ := makeTestManifest(t, "official/game-core", "1.1.0", map[string]string{
		"dist/index.mjs":   "export const v = 2;\n",
		"media/cover.webp": "RIFF\x04\x00\x00\x00WEBP",
		"AGENTS.md":        "# Core\n",
	})
	writeFile("components/game-core/component.json", v2Raw)

	// Another component matches the current working tree directly.
	uiRaw, uiLock := makeTestManifest(t, "official/virtual-input", "1.0.0", map[string]string{
		"dist/index.mjs":   "export const input = 1;\n",
		"media/cover.webp": "RIFF\x04\x00\x00\x00WEBP",
		"AGENTS.md":        "# Input\n",
	})
	writeFile("components/virtual-input/component.json", uiRaw)

	cardDir := t.TempDir()
	lock := EmptyLock()
	lock.Set([]Locked{v1Lock, uiLock})

	// No network client: must succeed purely from sourceDir (working tree + git history).
	catalog := Catalog{}
	hydrated, err := catalog.EnsureManifestCaches(context.Background(), cardDir, lock, RestoreOptions{SourceDir: sourceDir, Offline: true})
	if err != nil {
		t.Fatalf("EnsureManifestCaches from sourceDir: %v", err)
	}
	if hydrated != 2 {
		t.Fatalf("hydrated = %d, want 2", hydrated)
	}
	for _, item := range lock.Components {
		if _, err := ReadInstalledManifest(cardDir, item); err != nil {
			t.Fatalf("ReadInstalledManifest(%s): %v", item.ID, err)
		}
	}
}

func TestRestoreAllRestoresFilesAndManifestWithoutOverwritingEdits(t *testing.T) {
	files := map[string]string{
		"dist/index.mjs":   "export const ok = true;\n",
		"media/cover.webp": "RIFF\x04\x00\x00\x00WEBP",
		"AGENTS.md":        "# Core\n",
	}
	coreRaw, coreLock := makeTestManifest(t, "official/game-core", "1.0.0", files)
	sourceRaw := []byte(`{"protocol":1,"name":"official","owner":"hearthroom","contact":"https://github.com/hearthroom/components/issues","license":"MIT","title":{"zh-Hant":"官方","en":"Official"},"components":["components/game-core"]}`)

	var assetHits int
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		prefix := "/hearthroom/components/" + coreLock.Commit + "/"
		rel := strings.TrimPrefix(req.URL.Path, prefix)
		switch rel {
		case "hearthroom-source.json":
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(sourceRaw)))}, nil
		case "components/game-core/component.json":
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(coreRaw)))}, nil
		default:
			if sub, ok := strings.CutPrefix(rel, "components/game-core/"); ok {
				if body, found := files[sub]; found {
					assetHits++
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
				}
			}
			return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
	})}

	dir := t.TempDir()
	lock := EmptyLock()
	lock.Set([]Locked{coreLock})
	if err := SaveLock(dir, lock); err != nil {
		t.Fatal(err)
	}

	catalog := Catalog{GitHub: GitHub{HTTP: client}}
	// 1. Missing both files and manifest cache -> restores both.
	res, err := catalog.RestoreAll(context.Background(), dir, lock, RestoreOptions{})
	if err != nil {
		t.Fatalf("RestoreAll (cold): %v", err)
	}
	if res.RestoredComponents != 1 || res.RestoredManifests != 1 {
		t.Fatalf("unexpected cold restore result: %+v", res)
	}
	if err := VerifyLock(dir, lock); err != nil {
		t.Fatalf("VerifyLock: %v", err)
	}
	if _, err := ReadInstalledManifest(dir, coreLock); err != nil {
		t.Fatalf("ReadInstalledManifest: %v", err)
	}

	// 2. Delete ONLY manifest cache -> restores manifest without re-downloading asset files.
	if err := os.RemoveAll(filepath.Join(dir, ".hearthroom", "component-manifests")); err != nil {
		t.Fatal(err)
	}
	assetHitsBefore := assetHits
	res2, err := catalog.RestoreAll(context.Background(), dir, lock, RestoreOptions{})
	if err != nil {
		t.Fatalf("RestoreAll (manifest-only): %v", err)
	}
	if res2.RestoredComponents != 0 || res2.RestoredManifests != 1 || assetHits != assetHitsBefore {
		t.Fatalf("manifest-only restore: res=%+v assetHitsDelta=%d", res2, assetHits-assetHitsBefore)
	}

	// 3. Locally modified component file -> refuses to overwrite.
	if err := os.WriteFile(filepath.Join(dir, coreLock.Dir, "dist/index.mjs"), []byte("local edit"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.RestoreAll(context.Background(), dir, lock, RestoreOptions{}); err == nil {
		t.Fatal("expected RestoreAll to refuse overwriting modified local file")
	}
}

func TestEnsureManifestCachesRejectsHashMismatchAndTamperedCache(t *testing.T) {
	_, coreLock := makeTestManifest(t, "official/game-core", "1.0.0", map[string]string{
		"dist/index.mjs":   "export const x = 1;\n",
		"media/cover.webp": "RIFF\x04\x00\x00\x00WEBP",
		"AGENTS.md":        "# Core\n",
	})
	badClient := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"official/game-core","tampered":true}`))}, nil
	})}
	dir := t.TempDir()
	lock := EmptyLock()
	lock.Set([]Locked{coreLock})
	catalog := Catalog{GitHub: GitHub{HTTP: badClient}}
	if _, err := catalog.EnsureManifestCaches(context.Background(), dir, lock, RestoreOptions{}); err == nil {
		t.Fatal("expected mismatch error from tampered upstream")
	}

	// Pre-populate a tampered cache file; EnsureManifestCaches must refuse to overwrite it.
	cachePath := filepath.Join(dir, ".hearthroom", "component-manifests", coreLock.ManifestSHA256+".json")
	if err := os.MkdirAll(filepath.Dir(cachePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cachePath, []byte(`{"tampered":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.EnsureManifestCaches(context.Background(), dir, lock, RestoreOptions{}); err == nil {
		t.Fatal("expected error for tampered local cache")
	}
}

func TestGitShowFileRejectsOversizedBlobWithoutDeadlock(t *testing.T) {
	repo := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init")
	git("config", "user.name", "Tester")
	git("config", "user.email", "tester@example.com")
	// 256 KiB exceeds OS pipe buffer (~64 KiB) to verify no deadlock when capped at 1024 bytes.
	if err := os.WriteFile(filepath.Join(repo, "big.json"), []byte(strings.Repeat("x", 256<<10)), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "big.json")
	git("commit", "-m", "big")
	commit := git("rev-parse", "HEAD")

	_, err := gitShowFile(context.Background(), repo, commit, "big.json", 1024)
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("expected size-exceeded error, got: %v", err)
	}
}

func TestRestoreAllRestoresMissingSingleFileAndSubdirWithoutClobberingEdits(t *testing.T) {
	files := map[string]string{
		"dist/index.mjs":   "export const ok = true;\n",
		"media/cover.webp": "RIFF\x04\x00\x00\x00WEBP",
		"AGENTS.md":        "# Input\n",
	}
	raw, itemLock := makeTestManifest(t, "official/virtual-input", "1.0.0", files)

	sourceDir := t.TempDir()
	writeSource := func(rel string, data []byte) {
		t.Helper()
		full := filepath.Join(sourceDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeSource("components/virtual-input/component.json", raw)
	for p, body := range files {
		writeSource("components/virtual-input/"+p, []byte(body))
	}

	dir := t.TempDir()
	lock := EmptyLock()
	lock.Set([]Locked{itemLock})
	if err := SaveLock(dir, lock); err != nil {
		t.Fatal(err)
	}

	catalog := Catalog{}
	opts := RestoreOptions{SourceDir: sourceDir, Offline: true}
	if _, err := catalog.RestoreAll(context.Background(), dir, lock, opts); err != nil {
		t.Fatalf("initial restore: %v", err)
	}

	// Place an untracked note inside the component dir to verify it is preserved.
	untracked := filepath.Join(dir, itemLock.Dir, "notes.txt")
	if err := os.WriteFile(untracked, []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Delete a single locked file while keeping directory and sibling files intact.
	singleFile := filepath.Join(dir, itemLock.Dir, "dist/index.mjs")
	if err := os.Remove(singleFile); err != nil {
		t.Fatal(err)
	}
	res, err := catalog.RestoreAll(context.Background(), dir, lock, opts)
	if err != nil {
		t.Fatalf("RestoreAll (single missing file): %v", err)
	}
	if res.RestoredComponents != 1 || res.RestoredManifests != 0 {
		t.Fatalf("unexpected single-file restore result: %+v", res)
	}
	if err := VerifyLock(dir, lock); err != nil {
		t.Fatalf("VerifyLock after single-file restore: %v", err)
	}
	if note, err := os.ReadFile(untracked); err != nil || string(note) != "keep me" {
		t.Fatalf("untracked file was not preserved: %q %v", note, err)
	}

	// 2. Delete an entire subdirectory (dist/) AND the cached manifest.
	if err := os.RemoveAll(filepath.Join(dir, itemLock.Dir, "dist")); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(dir, ".hearthroom", "component-manifests")); err != nil {
		t.Fatal(err)
	}
	res2, err := catalog.RestoreAll(context.Background(), dir, lock, opts)
	if err != nil {
		t.Fatalf("RestoreAll (missing subdir + manifest): %v", err)
	}
	if res2.RestoredComponents != 1 || res2.RestoredManifests != 1 {
		t.Fatalf("unexpected subdir+manifest restore result: %+v", res2)
	}
	if err := VerifyLock(dir, lock); err != nil {
		t.Fatalf("VerifyLock after subdir restore: %v", err)
	}
	if _, err := ReadInstalledManifest(dir, itemLock); err != nil {
		t.Fatalf("ReadInstalledManifest after subdir restore: %v", err)
	}

	// 3. Delete one file AND modify another locked file locally -> must refuse without writing.
	if err := os.Remove(singleFile); err != nil {
		t.Fatal(err)
	}
	edited := filepath.Join(dir, itemLock.Dir, "AGENTS.md")
	if err := os.WriteFile(edited, []byte("author edit"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.RestoreAll(context.Background(), dir, lock, opts); err == nil {
		t.Fatal("expected error when another locked file is modified locally")
	}
	if _, err := os.Stat(singleFile); !os.IsNotExist(err) {
		t.Fatalf("missing file should not be written when sibling file was edited: %v", err)
	}
	if got, err := os.ReadFile(edited); err != nil || string(got) != "author edit" {
		t.Fatalf("local edit was clobbered: %q %v", got, err)
	}
}
