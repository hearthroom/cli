package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/auth"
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

func TestComponentShowLocalizedReadme(t *testing.T) {
	for _, tc := range []struct {
		name, ref, lang, path, query, body string
		readme, actual                     any
	}{
		{"old version", "official/demo@1.0.0", "ja", "/v1/components/official/demo", "lang=ja&version=1.0.0",
			`{"id":"official/demo","version":"1.0.0","title":"Demo","summary":"Guide","readme":"# 使い方\n","readmeLang":"ja"}`, "# 使い方\n", "ja"},
		{"default", "community/demo", "ko", "/v1/components/community/demo", "lang=ko",
			`{"id":"community/demo","title":"Demo","summary":"Guide","readme":"# Default","readmeLang":"default"}`, "# Default", "default"},
		{"legacy", "official/demo", "", "/v1/components/official/demo", "",
			`{"id":"official/demo","title":"Demo","summary":"Guide"}`, nil, nil},
		{"other source", "tools/demo", "en", "/v1/me/component-sources/example/tools/components/demo", "lang=en",
			`{"id":"tools/demo","added":true,"commit":"1111111111111111111111111111111111111111","title":"Demo","summary":"Guide","readme":"# Guide","readmeLang":"en"}`, "# Guide", "en"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := authTestEnv(t)
			t.Setenv(auth.EnvToken, "fixture")
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Path == "/v1/me/component-sources" {
					w.Write([]byte(`{"items":[{"owner":"example","repo":"tools","name":"tools"}]}`))
					return
				}
				if r.URL.Path != tc.path || r.URL.RawQuery != tc.query || r.Method != "GET" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
				}
				w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			args := []string{"--config-dir", cfg, "--site", srv.URL, "--json", "component", "show", tc.ref}
			if tc.lang != "" {
				args = append(args, "--lang", tc.lang)
			}
			out, _, err := runCLI(t, args...)
			if err != nil {
				t.Fatal(err)
			}
			var got map[string]any
			if err := json.Unmarshal([]byte(out), &got); err != nil {
				t.Fatal(err)
			}
			for key, want := range map[string]any{"readme": tc.readme, "readmeLang": tc.actual, "title": "Demo", "summary": "Guide"} {
				if v, ok := got[key]; !ok || v != want {
					t.Errorf("%s: got %v (present %v), want %v", key, v, ok, want)
				}
			}
		})
	}
}
