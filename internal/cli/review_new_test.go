package cli

import (
	"net/http"
	"reflect"
	"testing"

	"github.com/hearthroom/cli/internal/auth"
)

func TestNewCardReviewUsesSignedInReviewerEndpoints(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	t.Setenv(EnvReviewKey, "shadow-review-key-must-not-replace-reviewer-sign-in")
	const id = "submission-1"
	cases := []struct {
		args  []string
		path  string
		query map[string][]string
		body  map[string]any
	}{
		{[]string{"queue"}, "/v1/review/queue", map[string][]string{"tab": {"new"}, "lane": {"new"}}, nil},
		{[]string{"claim", id}, "/v1/review/" + id + "/claim", map[string][]string{"lane": {"new"}}, nil},
		{[]string{"show", id}, "/v1/review/" + id + "/detail", map[string][]string{"lane": {"new"}}, nil},
		{[]string{"approve", id, "--generation", "claim-1"}, "/v1/review/" + id + "/stamp", map[string][]string{"lane": {"new"}}, map[string]any{"generation": "claim-1", "verdict": "approve"}},
		{[]string{"approve", id, "--generation", "claim-1", "--not-game", "Plays as a chat story."}, "/v1/review/" + id + "/stamp", map[string][]string{"lane": {"new"}}, map[string]any{"generation": "claim-1", "verdict": "approve", "gameSkipReason": "Plays as a chat story."}},
		{[]string{"reject", id, "--generation", "claim-1", "--reason", "opening.no_reply_hook", "--note", "Make the opening actionable."}, "/v1/review/" + id + "/stamp", map[string][]string{"lane": {"new"}}, map[string]any{"generation": "claim-1", "verdict": "reject", "reasons": []any{"opening.no_reply_hook"}, "note": "Make the opening actionable."}},
		{[]string{"handover", id, "--generation", "claim-1", "--reason", "Please check the card's rating."}, "/v1/review/" + id + "/transfer-to-manual", nil, map[string]any{"generation": "claim-1", "reason": "Please check the card's rating."}},
	}
	for _, tc := range cases {
		t.Run(tc.args[0], func(t *testing.T) {
			srv, got := reviewAIServer(t, 200, `{"id":"submission-1"}`)
			args := append([]string{"review", "new"}, tc.args...)
			if _, _, err := runCLI(t, reviewAIArgs(srv, cfg, args...)...); err != nil {
				t.Fatal(err)
			}
			method := http.MethodPost
			if tc.args[0] == "queue" || tc.args[0] == "show" {
				method = http.MethodGet
			}
			if len(*got) != 1 {
				t.Fatalf("requests = %+v", *got)
			}
			req := (*got)[0]
			if req.method != method || req.path != tc.path || len(req.query) != len(tc.query) || !reflect.DeepEqual(req.body, tc.body) {
				t.Fatalf("unexpected request %+v", req)
			}
			for key, want := range tc.query {
				if !reflect.DeepEqual(req.query[key], want) {
					t.Fatalf("query %s = %v, want %v", key, req.query[key], want)
				}
			}
		})
	}
}
