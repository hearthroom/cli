package component

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/api"
)

func writeCheckDepsSourceFixture(t *testing.T, depsByComponent map[string]map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	var dirs []string
	for name, deps := range depsByComponent {
		compDir := filepath.Join(dir, "components", name)
		if err := os.MkdirAll(compDir, 0o755); err != nil {
			t.Fatal(err)
		}
		depsJSON := "{}"
		if len(deps) > 0 {
			parts := make([]string, 0, len(deps))
			for k, v := range deps {
				parts = append(parts, fmt.Sprintf("%q:%q", k, v))
			}
			depsJSON = "{" + strings.Join(parts, ",") + "}"
		}
		manifest := fmt.Sprintf(`{
  "id": "community/%s",
  "version": "1.0.0",
  "kind": "ui",
  "engine": "none",
  "rating": "G",
  "title": {"en": "Demo", "zh-Hant": "範例"},
  "summary": {"en": "Summary", "zh-Hant": "摘要"},
  "license": "MIT",
  "authors": ["tester"],
  "cover": "media/cover.webp",
  "entry": "dist/index.mjs",
  "requires": {"protocol": 2, "capabilities": [], "components": %s},
  "files": [{"path": "dist/index.mjs", "bytes": 1, "sha256": "%s"}],
  "provides": {"commands": [], "events": [], "contexts": [], "tools": [], "variables": null},
  "saveVersion": 1,
  "agentGuide": "AGENTS.md"
}`, name, depsJSON, digest([]byte("x")))
		if err := os.WriteFile(filepath.Join(compDir, ComponentFile), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
		dirs = append(dirs, "components/"+name)
	}
	compList := make([]string, len(dirs))
	for i, d := range dirs {
		compList[i] = fmt.Sprintf("%q", d)
	}
	source := fmt.Sprintf(`{
  "protocol": 1,
  "name": "community",
  "owner": "hearthroom",
  "contact": "https://example.test",
  "license": "MIT",
  "title": {"en": "Community", "zh-Hant": "社群"},
  "components": [%s]
}`, strings.Join(compList, ","))
	if err := os.WriteFile(filepath.Join(dir, SourceFile), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func sampleIndexJSON(entries ...string) string {
	return fmt.Sprintf(`{"protocol":1,"components":[%s]}`, strings.Join(entries, ","))
}

func sampleIndexEntry(id, version string) string {
	_, name, _ := strings.Cut(id, "/")
	return fmt.Sprintf(`{"id":%q,"version":%q,"kind":"core","engine":"none","title":{"en":"Core","zh-Hant":"核心"},"summary":{"en":"Core","zh-Hant":"核心"},"rating":"G","license":"MIT","dir":"components/%s"}`, id, version, name)
}

func TestCheckDependenciesLatestInPublicIndex(t *testing.T) {
	dir := writeCheckDepsSourceFixture(t, map[string]map[string]string{
		"alpha": {"official/game-core": "^1.0.7"},
		"beta":  {"official/game-core": "^1.0.0", "community/game-barrier": "^1.1.2"},
	})
	var officialReads, communityReads, tagReads int
	httpClient := &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Host {
		case "site.test":
			t.Fatalf("CheckDependencies must not call gated site API: %s", req.URL)
		case "api.github.com":
			tagReads++
			t.Fatalf("tag fallback should not run when raw index latest satisfies range: %s", req.URL)
		case "raw.githubusercontent.com":
			switch req.URL.Path {
			case "/hearthroom/components/main/hearthroom-index.json":
				officialReads++
				body := sampleIndexJSON(sampleIndexEntry("official/game-core", "1.0.8"))
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
			case "/hearthroom/components-community/main/hearthroom-index.json":
				communityReads++
				body := sampleIndexJSON(sampleIndexEntry("community/game-barrier", "1.1.4"))
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
			default:
				t.Fatalf("unexpected raw path: %s", req.URL.Path)
			}
		default:
			t.Fatalf("unexpected host: %s", req.URL.Host)
		}
		return nil, nil
	})}
	site := api.New("https://provider.test", "https://site.test", "fixture", nil)
	site.HTTP = httpClient
	cat := Catalog{Site: site, GitHub: GitHub{HTTP: httpClient}}

	if err := cat.CheckDependencies(context.Background(), dir); err != nil {
		t.Fatalf("CheckDependencies failed: %v", err)
	}
	if officialReads != 1 || communityReads != 1 || tagReads != 0 {
		t.Fatalf("unexpected fetch counts: official=%d community=%d tags=%d", officialReads, communityReads, tagReads)
	}
}

func TestCheckDependenciesFallsBackToGitHubTags(t *testing.T) {
	const commit = "2222222222222222222222222222222222222222"
	dir := writeCheckDepsSourceFixture(t, map[string]map[string]string{
		"alpha": {"official/game-core": "^1.0.7"},
	})
	t.Run("matching historical tag passes", func(t *testing.T) {
		var tagReads int
		httpClient := &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
			switch req.URL.Host {
			case "raw.githubusercontent.com":
				body := sampleIndexJSON(sampleIndexEntry("official/game-core", "2.0.0"))
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
			case "api.github.com":
				if req.URL.Path != "/repos/hearthroom/components/git/matching-refs/tags/game-core@" {
					t.Fatalf("unexpected tag path: %s", req.URL.Path)
				}
				tagReads++
				body := fmt.Sprintf(`[{"ref":"refs/tags/game-core@1.0.8","object":{"type":"commit","sha":%q}},{"ref":"refs/tags/game-core@2.0.0","object":{"type":"commit","sha":%q}}]`, commit, commit)
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
			default:
				t.Fatalf("unexpected host: %s", req.URL.Host)
			}
			return nil, nil
		})}
		cat := Catalog{GitHub: GitHub{HTTP: httpClient}}
		if err := cat.CheckDependencies(context.Background(), dir); err != nil {
			t.Fatalf("expected historical tag fallback to pass, got: %v", err)
		}
		if tagReads != 1 {
			t.Fatalf("expected 1 tag lookup, got %d", tagReads)
		}
	})

	t.Run("no matching historical tag fails clearly", func(t *testing.T) {
		httpClient := &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
			switch req.URL.Host {
			case "raw.githubusercontent.com":
				body := sampleIndexJSON(sampleIndexEntry("official/game-core", "2.0.0"))
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
			case "api.github.com":
				body := fmt.Sprintf(`[{"ref":"refs/tags/game-core@2.0.0","object":{"type":"commit","sha":%q}}]`, commit)
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
			default:
				t.Fatalf("unexpected host: %s", req.URL.Host)
			}
			return nil, nil
		})}
		cat := Catalog{GitHub: GitHub{HTTP: httpClient}}
		err := cat.CheckDependencies(context.Background(), dir)
		if err == nil || !strings.Contains(err.Error(), "official/game-core") || !strings.Contains(err.Error(), "2.0.0") {
			t.Fatalf("expected clear mismatch error, got: %v", err)
		}
	})
}

func TestCheckDependenciesSourceErrorsDoNotPassSilently(t *testing.T) {
	dir := writeCheckDepsSourceFixture(t, map[string]map[string]string{
		"alpha": {"official/game-core": "^1.0.7"},
	})
	cases := []struct {
		name      string
		transport fixtureTransport
		wantErr   string
	}{
		{
			name: "network unreachable",
			transport: func(req *http.Request) (*http.Response, error) {
				return nil, errors.New("dial tcp: connection refused")
			},
			wantErr: "connection refused",
		},
		{
			name: "HTTP 503",
			transport: func(req *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: io.NopCloser(strings.NewReader("unavailable"))}, nil
			},
			wantErr: "HTTP 503",
		},
		{
			name: "invalid JSON",
			transport: func(req *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("{broken"))}, nil
			},
			wantErr: "invalid hearthroom/components hearthroom-index.json",
		},
		{
			name: "schema invalid index",
			transport: func(req *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"protocol":999}`))}, nil
			},
			wantErr: "invalid hearthroom/components hearthroom-index.json",
		},
		{
			name: "duplicate component ID in index",
			transport: func(req *http.Request) (*http.Response, error) {
				body := sampleIndexJSON(
					sampleIndexEntry("official/game-core", "2.0.0"),
					sampleIndexEntry("official/game-core", "1.0.8"),
				)
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
			},
			wantErr: "duplicate component official/game-core",
		},
		{
			name: "dependency absent from index",
			transport: func(req *http.Request) (*http.Response, error) {
				body := sampleIndexJSON(sampleIndexEntry("official/engine-phaser", "1.0.3"))
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
			},
			wantErr: "not published",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cat := Catalog{GitHub: GitHub{HTTP: &http.Client{Transport: tc.transport}}}
			err := cat.CheckDependencies(context.Background(), dir)
			if err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error %q does not contain %q", err.Error(), tc.wantErr)
			}
		})
	}

	t.Run("non-curated dependency rejected before network", func(t *testing.T) {
		nonCuratedDir := writeCheckDepsSourceFixture(t, map[string]map[string]string{
			"alpha": {"alice/helper": "^1.0.0"},
		})
		cat := Catalog{GitHub: GitHub{HTTP: &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
			t.Fatalf("must not hit network for non-curated dep: %s", req.URL)
			return nil, nil
		})}}}
		err := cat.CheckDependencies(context.Background(), nonCuratedDir)
		if err == nil || !strings.Contains(err.Error(), "only official and community") {
			t.Fatalf("expected non-curated error, got: %v", err)
		}
	})

	t.Run("invalid semver constraint rejected before network", func(t *testing.T) {
		badRangeDir := writeCheckDepsSourceFixture(t, map[string]map[string]string{
			"alpha": {"official/game-core": "not-a-semver-range"},
		})
		cat := Catalog{GitHub: GitHub{HTTP: &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
			t.Fatalf("must not hit network for invalid semver range: %s", req.URL)
			return nil, nil
		})}}}
		err := cat.CheckDependencies(context.Background(), badRangeDir)
		if err == nil || !strings.Contains(err.Error(), "official/game-core") {
			t.Fatalf("expected invalid semver range error, got: %v", err)
		}
	})
}
