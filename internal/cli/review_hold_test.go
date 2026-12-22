package cli

import (
	"net/http"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/auth"
)

func TestReviewHoldUsesReviewerSession(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	// The automated review key must never place or release a hold.
	t.Setenv(EnvReviewKey, "shadow-key")
	cases := []struct {
		name string
		args []string
		path string
		body map[string]any
	}{
		{"hold", []string{"hold", "sub/1", "--generation", "g1"}, "/v1/review/sub%2F1/hold", map[string]any{"generation": "g1"}},
		{"hold with reason", []string{"hold", "s1", "--generation", "g1", "--reason", "Compare the source"}, "/v1/review/s1/hold", map[string]any{"generation": "g1", "reason": "Compare the source"}},
		{"unhold own", []string{"unhold", "s1", "--held-at", "1797945510436"}, "/v1/review/s1/unhold", map[string]any{"heldAt": float64(1797945510436)}},
		{"unhold", []string{"unhold", "s1", "--held-at", "1797945510436", "--reason", "Different plot"}, "/v1/review/s1/unhold", map[string]any{"heldAt": float64(1797945510436), "reason": "Different plot"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, got := reviewAIServer(t, 200, `{"hold":null}`)
			if _, _, err := runCLI(t, reviewAIArgs(srv, cfg, append([]string{"review"}, tc.args...)...)...); err != nil {
				t.Fatal(err)
			}
			if len(*got) != 1 {
				t.Fatalf("requests = %+v", *got)
			}
			req := (*got)[0]
			if req.method != http.MethodPost || req.path != tc.path || len(req.body) != len(tc.body) {
				t.Fatalf("unexpected request %+v", req)
			}
			for k, want := range tc.body {
				if req.body[k] != want {
					t.Fatalf("%s = %v, want %v", k, req.body[k], want)
				}
			}
		})
	}
}

func TestReviewHoldNeedsItsIdentifierBeforeRequest(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	for _, args := range [][]string{
		{"hold", "s1"}, {"hold", "s1", "--generation", " "},
		{"unhold", "s1", "--reason", "x"}, {"unhold", "s1", "--held-at", "0"},
	} {
		srv, got := reviewAIServer(t, 200, `{}`)
		if _, _, err := runCLI(t, reviewAIArgs(srv, cfg, append([]string{"review"}, args...)...)...); err == nil {
			t.Fatalf("%v was accepted", args)
		}
		if len(*got) != 0 {
			t.Fatalf("%v sent a request", args)
		}
	}
}

func TestReviewUnholdConflictShowsTheCurrentHold(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	srv, _ := reviewAIServer(t, 409, `{"error":"review_hold_changed","hold":{"holder":"Mika","at":9,"reason":"New finding","byMe":false}}`)
	_, _, err := runCLI(t, reviewAIArgs(srv, cfg, "review", "unhold", "s1", "--held-at", "5", "--reason", "x")...)
	if err == nil {
		t.Fatal("a stale release succeeded")
	}
	app, _, errOut := testApp()
	app.Out.Fail(err)
	if !strings.Contains(errOut.String(), "review_hold_changed") || !strings.Contains(errOut.String(), "New finding") {
		t.Fatalf("the current hold is missing: %s", errOut.String())
	}
}
