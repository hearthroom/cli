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
)

type gameRoundTrip func(*http.Request) (*http.Response, error)

func (f gameRoundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestGameTrialWritesGameAfterCardCapabilities(t *testing.T) {
	dir := t.TempDir()
	for name, data := range map[string]string{
		"card.json":      `{"formatVersion":1,"name":"Trial game","language":"en","game":{"engine":"dom","howToPlay":"Collect a token.","tags":[21,19]}}`,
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
					Tags []int `json:"tags"`
				} `json:"game"`
				Lock    json.RawMessage `json:"componentLock"`
				Hosting json.RawMessage `json:"hosting"`
			}
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if body.Version != 6 || body.GameVersion != 2 || !reflect.DeepEqual(body.Game.Tags, []int{21, 19}) {
				t.Fatalf("unexpected declaration: %+v", body)
			}
			response = fmt.Sprintf(`{"version":7,"gameContractVersion":2,"game":{"engine":"dom","howToPlay":"Collect a token.","tags":[21,19]},"componentLock":%s,"hosting":%s}`, body.Lock, body.Hosting)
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
