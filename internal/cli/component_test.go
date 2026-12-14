package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/output"
)

func TestComponentPackChecksFilesAndIndex(t *testing.T) {
	root := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		file := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) []byte {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	const manifest = "components/replay/component.json"
	const index = "hearthroom-index.json"
	write("hearthroom-source.json", `{"protocol":1,"name":"community","owner":"hearthroom","contact":"https://github.com/hearthroom/components-community/issues","license":"MIT","title":{"zh-Hant":"社群","en":"Community"},"components":["components/replay"]}`)
	write(manifest, `{"id":"community/replay","version":"1.0.0","kind":"core","engine":"none","title":{"zh-Hant":"重播","en":"Replay"},"summary":{"zh-Hant":"重播紀錄","en":"Replay a log"},"rating":"R","authors":["sample"],"cover":"media/cover.webp","requires":{"protocol":1,"capabilities":[],"components":{}},"entry":"dist/index.mjs","provides":{"commands":[],"events":[],"contexts":[],"tools":[],"variables":null},"saveVersion":1,"agentGuide":"AGENTS.md"}`)
	write("components/replay/dist/index.mjs", "export const replay = () => []\n")
	write("components/replay/media/cover.webp", "RIFF\x04\x00\x00\x00WEBP")
	write("components/replay/AGENTS.md", "Replay guide\n")

	run := func(args ...string) (string, error) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		app := &App{Out: output.Printer{Out: &stdout, Err: &stderr}}
		cmd := app.rootCommand()
		cmd.SetArgs(append([]string{"--config-dir", t.TempDir(), "--site", "https://example.test", "--json", "component"}, args...))
		err := cmd.Execute()
		return stdout.String(), err
	}
	if _, err := run("pack", root, "--repo", "hearthroom/components-community"); err != nil {
		t.Fatal(err)
	}
	if !json.Valid(read(index)) || !bytes.Contains(read(index), []byte(`"rating": "R"`)) {
		t.Fatalf("incorrect index: %s", read(index))
	}
	beforeManifest, beforeIndex := read(manifest), read(index)
	if _, err := run("pack", "--check", root); err != nil {
		t.Fatal(err)
	}
	write(index, `{"protocol":1,"components":[]}`)
	if _, err := run("pack", "--check", root); err == nil || !strings.Contains(err.Error(), index) {
		t.Fatalf("stale index: %v", err)
	}
	write(index, string(beforeIndex))
	write("components/replay/dist/index.mjs", "export const replay = () => [1]\n")
	if _, err := run("pack", "--check", root); err == nil || !strings.Contains(err.Error(), manifest) {
		t.Fatalf("changed file: %v", err)
	}
	if !bytes.Equal(beforeManifest, read(manifest)) || !bytes.Equal(beforeIndex, read(index)) {
		t.Fatal("pack --check changed committed metadata")
	}
}
