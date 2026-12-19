package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/auth"
	"github.com/hearthroom/cli/internal/card"
)

func TestCardWithdrawSuccess(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	var gotPath, gotMethod string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = w.Write([]byte(`{"withdrawn":true,"cardId":"100042","submissionId":"sub-9","versionId":"ver-3","previousStatus":"pending","status":"superseded","publicVersionId":"ver-2","access":"public"}`))
	}))
	defer srv.Close()

	// By community card number.
	out, _, err := runCLI(t, "card", "withdraw", "100042", "--api", srv.URL, "--site", srv.URL, "--config-dir", cfg)
	if err != nil {
		t.Fatalf("withdraw by card number failed: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/v1/me/cards/100042/submissions/withdraw" {
		t.Fatalf("unexpected request: %s %s", gotMethod, gotPath)
	}
	if opID, _ := gotBody["operationId"].(string); len(opID) != 36 {
		t.Fatalf("expected UUID operationId in body, got %v", gotBody)
	}
	if !strings.Contains(out, "sub-9") || !strings.Contains(out, "ver-2") || !strings.Contains(out, "public") {
		t.Fatalf("unexpected human output: %s", out)
	}

	// JSON mode by linked card folder.
	dir := ratingFolder(t, card.State{Target: "owned", RoleID: "role-1", API: srv.URL})
	out, _, err = runCLI(t, "card", "withdraw", dir, "--json", "--api", srv.URL, "--site", srv.URL, "--config-dir", cfg)
	if err != nil {
		t.Fatalf("withdraw by folder failed: %v", err)
	}
	if gotPath != "/v1/me/cards/role-1/submissions/withdraw" {
		t.Fatalf("expected folder roleId path, got %s", gotPath)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["withdrawn"] != true || payload["submissionId"] != "sub-9" {
		t.Fatalf("unexpected json output: %s", out)
	}
}

func TestCardWithdrawNoPendingShowsClearMessage(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")

	cases := []struct {
		name   string
		body   string
		expect string
	}{
		{"none", `{"error":"no_pending_submission","latestStatus":null}`, "no pending review submission"},
		{"approved", `{"error":"no_pending_submission","latestStatus":"approved"}`, "already approved"},
		{"rejected", `{"error":"no_pending_submission","latestStatus":"rejected"}`, "already rejected"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(409)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			_, _, err := runCLI(t, "card", "withdraw", "100042", "--api", srv.URL, "--site", srv.URL, "--config-dir", cfg)
			if err == nil {
				t.Fatal("expected error for 409 no_pending_submission")
			}
			if !strings.Contains(err.Error(), tc.expect) {
				t.Fatalf("expected %q in error, got %q", tc.expect, err.Error())
			}
		})
	}
}

func TestCardWithdrawDeniedAndInvalidTargets(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(403)
		_, _ = w.Write([]byte(`{"error":"not_the_author"}`))
	}))
	defer srv.Close()
	if _, _, err := runCLI(t, "card", "withdraw", "100042", "--api", srv.URL, "--site", srv.URL, "--config-dir", cfg); err == nil {
		t.Fatal("expected 403 error")
	}

	trial := ratingFolder(t, card.State{Target: "trial", RoleID: "trial-1"})
	if _, _, err := runCLI(t, "card", "withdraw", trial, "--api", srv.URL, "--site", srv.URL, "--config-dir", cfg); err == nil {
		t.Fatal("expected trial folder to be rejected")
	}
}
