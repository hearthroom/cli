package component

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/api"
)

type fixtureTransport func(*http.Request) (*http.Response, error)

func (f fixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestPersonalInstallUsesAccountAndTaggedCommit(t *testing.T) {
	const commit = "1111111111111111111111111111111111111111"
	const file = "abc"
	const id = "demo-tools/doors"
	const version = "1.2.3"
	manifest := fmt.Sprintf(`{"id":%q,"version":%q,"kind":"template","engine":"none","rating":"G","title":{"en":"Doors","zh-Hant":"門"},"summary":{"en":"Open a door","zh-Hant":"開門"},"license":"MIT","authors":["demo"],"cover":"media/cover.webp","requires":{"protocol":2,"capabilities":[],"components":{}},"files":[{"path":"assets/test.txt","bytes":3,"sha256":%q}],"provides":{"commands":[],"events":[],"contexts":[],"tools":[],"variables":null},"saveVersion":1,"agentGuide":"AGENTS.md"}`, id, version, digest([]byte(file)))
	cases := []struct {
		name   string
		token  string
		owner  string
		status int
		code   string
	}{
		{"account-a", "a", "alpha", 200, ""},
		{"account-b", "b", "bravo", 200, ""},
		{"tag moved", "a", "alpha", 409, "tag_commit_mismatch"},
		{"tag blocked", "a", "alpha", 403, "source_blocked"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := tc.owner + "/game-tools"
			var downloaded int
			var wantLang string
			client := api.New("https://provider.test", "https://site.test", "fixture", func(context.Context) (string, error) {
				return tc.token, nil
			})
			client.HTTP = &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
				var body string
				status := http.StatusOK
				switch req.URL.Host {
				case "site.test":
					if req.Header.Get("Authorization") != "Bearer "+tc.token {
						t.Fatal("wrong account")
					}
					switch req.URL.Path {
					case "/v1/me/component-sources":
						body = fmt.Sprintf(`{"items":[{"owner":%q,"repo":"game-tools","name":"demo-tools"}],"max":20}`, tc.owner)
					case "/v1/me/component-sources/" + repo + "/components/doors":
						q := req.URL.Query()
						if q.Get("lang") != wantLang || q.Get("commit") != commit || q.Get("install") != "1" || q.Get("version") != version {
							t.Fatalf("unexpected install proof: %v", q)
						}
						body = fmt.Sprintf(`{"id":%q,"version":%q,"dir":"components/doors","commit":%q,"added":true,"rating":"G","license":"MIT","readme":"# Doors","readmeLang":"default","manifest":%s}`, id, version, commit, manifest)
						if tc.status != 200 {
							status = tc.status
							body = fmt.Sprintf(`{"error":%q}`, tc.code)
						}
					default:
						t.Fatalf("unexpected site path %s", req.URL.Path)
					}
				case "api.github.com":
					if req.Header.Get("Authorization") != "" || req.URL.Path != "/repos/"+repo+"/git/matching-refs/tags/doors@" {
						t.Fatalf("unexpected GitHub tag request %s", req.URL)
					}
					body = fmt.Sprintf(`[{"ref":"refs/tags/doors@1.2.3","object":{"type":"commit","sha":%q}}]`, commit)
				case "raw.githubusercontent.com":
					if req.Header.Get("Authorization") != "" || !strings.HasPrefix(req.URL.Path, "/"+repo+"/"+commit+"/") {
						t.Fatalf("asset was not pinned to the authorized account repository: %s", req.URL)
					}
					downloaded++
					switch {
					case strings.HasSuffix(req.URL.Path, "/hearthroom-source.json"):
						body = `{"protocol":1,"name":"demo-tools","owner":"demo","contact":"https://example.test","license":"MIT","title":{"en":"Demo","zh-Hant":"範例"},"components":["components/doors"]}`
					case strings.HasSuffix(req.URL.Path, "/component.json"):
						body = manifest
					case strings.HasSuffix(req.URL.Path, "/assets/test.txt"):
						body = file
					default:
						t.Fatalf("unexpected file %s", req.URL)
					}
				default:
					t.Fatalf("unexpected host %s", req.URL.Host)
				}
				return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			catalog := Catalog{Site: client, GitHub: GitHub{HTTP: client.HTTP}}
			lock, packages, err := catalog.Plan(context.Background(), EmptyLock(), []string{id + "@" + version}, false)
			if tc.status != 200 {
				if err == nil || !strings.Contains(err.Error(), tc.code) || downloaded != 0 {
					t.Fatalf("blocked tag reached raw content: %v, downloads=%d", err, downloaded)
				}
				return
			}
			if err != nil || len(packages) != 1 || packages[0].Lock.Source != "github:"+repo || packages[0].Lock.Commit != commit {
				t.Fatalf("unexpected install plan: %+v, %v", packages, err)
			}
			wantLang = "zh-Hans"
			catalog.Lang = wantLang
			detail, err := catalog.LookupPersonal(t.Context(), id, version, nil, nil)
			if err != nil || detail.Readme == nil || *detail.Readme != "# Doors" || detail.ReadmeLang == nil || *detail.ReadmeLang != "default" || detail.Commit != commit {
				t.Fatalf("wrong tagged README: %+v, %v", detail, err)
			}
			dir := t.TempDir()
			if err := Install(dir, lock, packages); err != nil {
				t.Fatal(err)
			}
			readback, err := LoadLock(dir)
			if err != nil || len(readback.Components) != 1 {
				t.Fatalf("read lock: %+v %v", readback, err)
			}
			raw, _ := json.Marshal(readback.Components[0])
			if !strings.Contains(string(raw), digest([]byte(manifest))) {
				t.Fatalf("lock has no exact manifest digest: %s", raw)
			}
		})
	}
}
