package cli

import (
	"net/http"
	"testing"

	"github.com/hearthroom/cli/internal/auth"
)

func TestReviewCardModerationUsesReviewerSession(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	t.Setenv(EnvReviewKey, "shadow-key")
	const operationID = "00112233-4455-4677-8899-aabbccddeeff"
	cases := []struct {
		name   string
		args   []string
		method string
		path   string
		reason string
	}{
		{"delete", []string{"delete", "105309", "--reason", "Card policy violation", "--operation-id", operationID}, http.MethodPost, "/v1/review/cards/105309/delete", "Card policy violation"},
		{"restore", []string{"restore", "105309", "--operation-id", operationID}, http.MethodPost, "/v1/review/cards/105309/restore", ""},
		{"list", []string{"deleted", "list"}, http.MethodGet, "/v1/review/cards/deleted", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, got := reviewAIServer(t, 200, `{"ok":true}`)
			args := append([]string{"review", "card"}, tc.args...)
			if _, _, err := runCLI(t, reviewAIArgs(srv, cfg, args...)...); err != nil {
				t.Fatal(err)
			}
			if len(*got) != 1 {
				t.Fatalf("requests = %+v", *got)
			}
			req := (*got)[0]
			if req.method != tc.method || req.path != tc.path {
				t.Fatalf("unexpected request %+v", req)
			}
			if tc.method == http.MethodPost && req.body["operationId"] != operationID {
				t.Fatalf("operationId = %v", req.body["operationId"])
			}
			if tc.reason != "" && req.body["reason"] != tc.reason {
				t.Fatalf("reason = %v", req.body["reason"])
			}
		})
	}
}

func TestReviewCardDeleteRequiresReasonBeforeRequest(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	srv, got := reviewAIServer(t, 200, `{"ok":true}`)
	args := reviewAIArgs(srv, cfg, "review", "card", "delete", "105309", "--reason", "   ")
	if _, _, err := runCLI(t, args...); err == nil {
		t.Fatal("delete accepted a blank reason")
	}
	if len(*got) != 0 {
		t.Fatal("invalid delete sent a request")
	}
}
