package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/auth"
)

// media rm deletes unused files at once, asks for --yes where only drafts or
// already played cards are left, and never deletes what a public card uses.
func TestMediaRemoveExplainsWhatStillUsesAFile(t *testing.T) {
	var calls []map[string]any
	use := func(id, reason string, cards ...any) map[string]any {
		return map[string]any{"imageId": id, "reason": reason, "cards": cards}
	}
	card := func(id, name, reason string) map[string]any {
		return map[string]any{"roleId": id, "name": name, "reason": reason}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/open/v1/image/delete", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		calls = append(calls, body)
		data := map[string]any{
			"deleted": []string{"free"}, "missing": []string{"gone"}, "failed": []string{},
			"blocked":      []any{use("pub", "public", card("r1", "Lighthouse", "public"))},
			"needsConfirm": []any{use("old", "played", card("r2", "Last train", "played")), use("js", "unlinked")},
			"confirm":      "tok",
		}
		if body["dryRun"] == true {
			data["deleted"] = []string{}
		} else if body["confirm"] == "tok" {
			data["deleted"], data["needsConfirm"] = []string{"free", "old", "js"}, []any{}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": data})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	t.Setenv(auth.EnvToken, "tok")
	args := []string{"media", "rm", "free", "pub", "old", "js", "gone", "--api", srv.URL, "--config-dir", t.TempDir()}

	out, _, err := runCLI(t, args...)
	if err == nil {
		t.Fatal("files left in place must exit with an error")
	}
	if len(calls) != 1 || calls[0]["confirm"] != nil || !reflect.DeepEqual(calls[0]["imageIds"], []any{"free", "pub", "old", "js", "gone"}) {
		t.Fatalf("calls = %v", calls)
	}
	for _, want := range []string{
		"free deleted",
		"pub: not deleted, still in use",
		"r1  Lighthouse (public)",
		"old: not deleted, needs confirmation",
		"r2  Last train (people who have played it can still open it)",
		"js: not deleted, no card names it",
		"gone: FAILED: not in your media library",
		"--yes",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}

	out, _, err = runCLI(t, append(args, "--yes", "--json")...)
	if err == nil || len(calls) != 3 || calls[1]["dryRun"] != true || calls[2]["confirm"] != "tok" || calls[2]["dryRun"] != nil {
		t.Fatalf("--yes calls = %v, %v", calls, err)
	}
	var res struct {
		Results []removeResult `json:"results"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil || len(res.Results) != 5 {
		t.Fatalf("json: %s %v", out, err)
	}
	if !res.Results[0].Deleted || !res.Results[1].Blocked || res.Results[1].UsedBy[0]["reason"] != "public" || !res.Results[2].Deleted || !res.Results[3].Deleted || res.Results[4].Error == "" {
		t.Fatalf("results = %+v", res.Results)
	}
}
