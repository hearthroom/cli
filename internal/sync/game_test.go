package sync

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/api"
	"github.com/hearthroom/cli/internal/card"
	"github.com/hearthroom/cli/internal/game"
)

type gameRoundTrip func(*http.Request) (*http.Response, error)

func (f gameRoundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestGameTrialWritesGameAfterCardCapabilities(t *testing.T) {
	dir := t.TempDir()
	for name, data := range map[string]string{
		"card.json":      `{"formatVersion":1,"name":"Trial game","language":"en","game":{"engine":"dom","tags":[21,19]}}`,
		"rules.json":     `{"pageMode":"sandbox","rules":[]}`,
		"definition.md":  "A game",
		"variables.json": `{"convention":"plain","data":{"turn":0}}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f, err := card.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	var steps []string
	client := api.New("https://provider.test", "", "fixture", func(context.Context) (string, error) { return "test", nil })
	client.HTTP = &http.Client{Transport: gameRoundTrip(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "provider.test" || req.Header.Get("Authorization") != "Bearer test" {
			t.Fatalf("unexpected request: %s", req.URL)
		}
		var response string
		switch {
		case req.Method == "PUT" && strings.HasPrefix(req.URL.Path, "/open/v1/trial-cards/"):
			steps = append(steps, "card")
			var body map[string]json.RawMessage
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if len(body["state"]) == 0 || len(body["game"]) != 0 {
				t.Fatalf("the trial must save capabilities before its declaration: %v", body)
			}
			response = `{"roleId":"role-fixture","created":true,"changed":["state"]}`
		case req.Method == "GET" && req.URL.Path == "/open/v1/role/author-asset":
			steps = append(steps, "read")
			response = `{"version":6,"pageMode":"sandbox","rules":[]}`
		case req.Method == "PUT" && req.URL.Path == "/open/v1/role/role-fixture/author-asset":
			steps = append(steps, "game")
			var body struct {
				Version     int `json:"version"`
				GameVersion int `json:"gameContractVersion"`
				Game        struct {
					Instructions json.RawMessage `json:"howToPlay"`
					Tags         []int           `json:"tags"`
					PromoImages  json.RawMessage `json:"promoImages"`
				} `json:"game"`
				Lock    json.RawMessage `json:"componentLock"`
				Hosting json.RawMessage `json:"hosting"`
			}
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if body.Game.Instructions != nil {
				t.Fatal("sent obsolete instructions")
			}
			if len(body.Game.PromoImages) != 0 {
				t.Errorf("omitted images must not send promoImages: %s", body.Game.PromoImages)
			}
			if body.Version != 6 || body.GameVersion != 2 || !reflect.DeepEqual(body.Game.Tags, []int{21, 19}) {
				t.Fatalf("unexpected declaration: %+v", body)
			}
			response = fmt.Sprintf(`{"version":7,"gameContractVersion":2,"game":{"engine":"dom","tags":[21,19]},"componentLock":%s,"hosting":%s}`, body.Lock, body.Hosting)
		default:
			t.Fatalf("unexpected %s %s", req.Method, req.URL)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(response))}, nil
	})}
	if _, err := Push(context.Background(), client, f, PushOptions{}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(steps, []string{"card", "read", "game"}) || f.State.GameContractVersion != 2 {
		t.Fatalf("steps: %v, state: %+v", steps, f.State)
	}
}

func TestClassicGameResubmitPreservesImages(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"card.json":            `{"formatVersion":1,"name":"Story","language":"en","game":{"engine":"none","howToPlay":"Choose.","tags":[19]}}`,
		"definition.md":        "A story",
		"rules.json":           `{"pageMode":"classic","rules":[]}`,
		"hearthroom.lock.json": "broken",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f, err := card.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	client := api.New("https://provider.test", "", "fixture", func(context.Context) (string, error) { return "test", nil })
	const prior = "https://media.example.test/old.png"
	const next = "https://media.example.test/new.png"
	const published = "https://media.example.test/published/copy.png"
	current := `{"version":2,"pageMode":"classic","rules":[],"gameDraft":{"promoImages":["` + prior + `"]}}`
	var writes int
	client.HTTP = &http.Client{Transport: gameRoundTrip(func(req *http.Request) (*http.Response, error) {
		var response string
		switch {
		case req.Method == "PUT" && strings.HasPrefix(req.URL.Path, "/open/v1/trial-cards/"):
			response = `{"roleId":"role-fixture","created":true}`
		case req.Method == "GET" && req.URL.Path == "/open/v1/role/author-asset":
			response = current
		case req.Method == "PUT" && req.URL.Path == "/open/v1/role/role-fixture/author-asset":
			writes++
			var body map[string]json.RawMessage
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if body["componentLock"] != nil || body["hosting"] != nil || string(body["pageMode"]) != `"classic"` {
				t.Fatal("classic declaration changed sandbox metadata or page mode")
			}
			var declaration map[string]json.RawMessage
			if err := json.Unmarshal(body["game"], &declaration); err != nil {
				t.Fatal(err)
			}
			if _, ok := declaration["howToPlay"]; ok {
				t.Fatal("forwarded legacy instructions")
			}
			switch writes {
			case 1:
				if string(declaration["engine"]) != `"none"` || string(declaration["tags"]) != "[19]" || string(body["gameContractVersion"]) != "2" {
					t.Fatal("missing game declaration")
				}
				if _, ok := declaration["promoImages"]; ok {
					t.Fatal("must omit promoImages on resubmission")
				}
				declaration["promoImages"] = json.RawMessage(`["` + prior + `"]`)
			case 2, 3:
				if string(declaration["promoImages"]) != `["`+next+`"]` {
					t.Fatalf("expected explicit image replacement, got %s", declaration["promoImages"])
				}
				declaration["promoImages"] = json.RawMessage(`["` + published + `"]`)
			case 4:
				if string(body["game"]) != "null" {
					t.Fatal("withdrawal must send game:null")
				}
			default:
				t.Fatal("unexpected write")
			}
			saved, err := json.Marshal(declaration)
			if err != nil {
				t.Fatal(err)
			}
			current = fmt.Sprintf(`{"version":%d,"pageMode":"classic","rules":[],"gameContractVersion":2,"game":%s}`, 2+writes, saved)
			response = current
		default:
			t.Fatalf("unexpected request %s %s", req.Method, req.URL.Path)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(response))}, nil
	})}
	if _, err = Push(t.Context(), client, f, PushOptions{}); err != nil {
		t.Fatal(err)
	}
	if writes != 1 {
		t.Fatal("missing game submission")
	}
	meta, findings := game.Check(f, false)
	if len(findings) != 0 {
		t.Fatal(findings)
	}
	save := func(want bool) {
		t.Helper()
		changed, err := saveGameAuthoring(t.Context(), client, f, "role-fixture", PushOptions{game: meta})
		if err != nil || changed != want {
			t.Fatalf("changed=%t want %t: %v", changed, want, err)
		}
	}
	save(false)
	file := filepath.Join(dir, "cover.png")
	if err := os.WriteFile(file, []byte("\x89PNG\r\n\x1a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	hash, err := card.FileDigest(file)
	if err != nil {
		t.Fatal(err)
	}
	f.State.GameAssets = map[string]card.Asset{"game/cover.png": {SHA256: hash, URL: next}}
	meta.Game.PromoImages = []string{"cover.png"}
	save(true)
	save(false)
	// A different published copy is a real remote change, even at the same count.
	current = strings.Replace(current, published, prior, 1)
	save(true)
	save(false)
	meta.Game = nil
	meta.ClearGame = true
	meta.ContractVersion = 0
	save(true)
	if writes != 4 {
		t.Fatalf("unexpected changes: %d", writes)
	}
}

func TestPullIgnoresLegacyGameInstructions(t *testing.T) {
	f := &card.Folder{Dir: t.TempDir()}
	asset := &card.RemoteAsset{GameContractVersion: 2, Game: json.RawMessage(`{"engine":"none","howToPlay":"Legacy text","tags":[19]}`)}
	if err := pullGameAuthoring(t.Context(), &api.Client{}, f, asset, &PullResult{}); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(f.Manifest.Extra["game"])
	if err != nil || strings.Contains(string(data), "howToPlay") || !strings.Contains(string(data), `"tags":[19]`) {
		t.Fatalf("unexpected pulled game: %s %v", data, err)
	}
}

func TestPushRefreshManifestFlag(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "assets/game"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		"card.json":                  `{"formatVersion":1,"name":"Refresh game","language":"en","game":{"engine":"dom","tags":[19]},"hosting":{"assets":"library"}}`,
		"rules.json":                 `{"pageMode":"sandbox","rules":[{"id":"game-launch","name":"Launch","find":"⟦launch⟧","replace":"<script>/*hr:manifest*/{}/*/hr:manifest*/</script>","enabled":true}]}`,
		"definition.md":              "A game",
		"variables.json":             `{"convention":"plain","data":{"turn":0}}`,
		"assets/game/definition.mjs": "export const v = 1;\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	initial, err := game.Manifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := game.SaveAssets(dir, initial); err != nil {
		t.Fatal(err)
	}
	beforeManifest, err := os.ReadFile(filepath.Join(dir, game.AssetFile))
	if err != nil {
		t.Fatal(err)
	}
	// Modify an asset file so assets/manifest.json becomes stale.
	if err := os.WriteFile(filepath.Join(dir, "assets/game/definition.mjs"), []byte("export const v = 2;\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	client := api.New("https://provider.test", "", "fixture", func(context.Context) (string, error) { return "test", nil })
	client.HTTP = &http.Client{Transport: gameRoundTrip(func(req *http.Request) (*http.Response, error) {
		var response string
		switch {
		case req.Method == "PUT" && strings.HasPrefix(req.URL.Path, "/open/v1/trial-cards/"):
			response = `{"roleId":"role-refresh","created":true}`
		case req.Method == "GET" && req.URL.Path == "/open/v1/role/author-asset":
			response = `{"version":1,"pageMode":"sandbox","rules":[{"id":"game-launch","name":"Launch","find":"⟦launch⟧","replace":"<script>/*hr:manifest*/{}/*/hr:manifest*/</script>","enabled":true}]}`
		case req.Method == "GET" && req.URL.Path == "/open/v1/image/list":
			response = `{"data":{"byteQuota":2147483648}}`
		case req.Method == "POST" && req.URL.Path == "/open/v1/image/uploadIntent":
			response = `{"data":{"uploadId":"u1","uploadUrl":"https://provider.test/put-asset","contentType":"text/javascript"}}`
		case req.Method == "PUT" && req.URL.Path == "/put-asset":
			io.Copy(io.Discard, req.Body)
			response = ``
		case req.Method == "POST" && req.URL.Path == "/open/v1/image/uploadComplete":
			response = `{"data":{"imageId":"img1","imageUrl":"https://media.example.test/game-assets/def.mjs","fileName":"def.mjs"}}`
		case req.Method == "PUT" && req.URL.Path == "/open/v1/role/role-refresh/author-asset":
			response = `{"version":2,"gameContractVersion":2,"game":{"engine":"dom","tags":[19]},"componentLock":{"lock":1,"components":[],"hosting":{"assets":"library"}},"hosting":{"assets":"library"}}`
		default:
			t.Fatalf("unexpected %s %s", req.Method, req.URL)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(response))}, nil
	})}

	// Without RefreshManifest: must fail due to stale assets/manifest.json.
	f, err := card.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Push(t.Context(), client, f, PushOptions{}); err == nil || !strings.Contains(err.Error(), "manifest") {
		t.Fatalf("expected stale manifest error, got: %v", err)
	}

	// With RefreshManifest + DryRun: must succeed without writing assets/manifest.json.
	f, err = card.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Push(t.Context(), client, f, PushOptions{DryRun: true, RefreshManifest: true}); err != nil {
		t.Fatalf("dry-run refresh manifest failed: %v", err)
	}
	afterDryRun, err := os.ReadFile(filepath.Join(dir, game.AssetFile))
	if err != nil {
		t.Fatal(err)
	}
	if string(afterDryRun) != string(beforeManifest) {
		t.Fatal("dry-run with RefreshManifest must not modify assets/manifest.json on disk")
	}

	// With RefreshManifest: updates assets/manifest.json on disk and succeeds.
	f, err = card.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Push(t.Context(), client, f, PushOptions{RefreshManifest: true}); err != nil {
		t.Fatalf("push with RefreshManifest failed: %v", err)
	}
	if err := game.CheckAssetManifest(dir); err != nil {
		t.Fatalf("expected refreshed assets/manifest.json to be valid: %v", err)
	}
}
