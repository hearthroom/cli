package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/auth"
)

const (
	proposalOp    = "00112233-4455-4677-8899-aabbccddeeff"
	proposalCard  = `{"card":{"id":"123456","status":"approved","version":"v4","publicBlocked":false,"canCorrectRating":true,"coverUrl":"https://img.invalid/SECRET"},"cases":[{"status":"pending","reason":"SECRET"}]}`
	proposalView  = `{"cardId":123456,"version":"v4","expectedEpoch":0,"availability":"available","actions":["make_private","delete"],"detail":{"document":"SECRET"}}`
	proposalReply = `{"id":"proposal-1","cardId":123456,"action":"make_private","version":"v4","expectedEpoch":0,"status":"pending","name":"SECRET","coverUrl":"https://img.invalid/SECRET"}`
)

func proposalFixture(t *testing.T, card, view string, status int, reply string) ([]string, *[]reviewAIRequest) {
	t.Helper()
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	t.Setenv(EnvReviewKey, "shadow-key")
	var got []reviewAIRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" || r.Header.Get("X-Review-Agent-Key") != "" {
			t.Error("expected signed-in reviewer only")
		}
		req := reviewAIRequest{method: r.Method, path: r.URL.RequestURI()}
		if r.Method == "POST" {
			if err := json.NewDecoder(r.Body).Decode(&req.body); err != nil {
				t.Error(err)
			}
		}
		got = append(got, req)
		switch r.Method + " " + req.path {
		case "GET /v1/moderation/capabilities":
			io.WriteString(w, `{"moderationV2":true}`)
		case "GET /v1/moderation/cards/123456":
			io.WriteString(w, card)
		case "GET /v1/moderation/cards/123456/detail":
			io.WriteString(w, view)
		case "POST /v1/moderation/proposals":
			w.WriteHeader(status)
			io.WriteString(w, reply)
		default:
			t.Errorf("unexpected request %+v", req)
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return reviewAIArgs(srv, cfg, "review", "propose", "123456", "--action", "make_private", "--reason", " Staff only "), &got
}

func runProposal(t *testing.T, args []string) map[string]any {
	t.Helper()
	out, stderr, err := runCLI(t, args...)
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if json.Unmarshal([]byte(out), &v) != nil || strings.Contains(out+stderr, "SECRET") || !strings.Contains(out, "another reviewer approves") {
		t.Fatalf("unsafe or unclear output %s %s", out, stderr)
	}
	return v
}

func TestReviewProposePreviewAndSubmit(t *testing.T) {
	args, got := proposalFixture(t, proposalCard, proposalView, 201, proposalReply)
	args = append(args, "--author-note", " Please revise ", "--operation-id", proposalOp)
	v := runProposal(t, args)
	if len(*got) != 3 || v["cardNumber"] != "123456" || v["public"] != true || v["hasOpenProposal"] != false || v["reviewerReason"] != "Staff only" || v["authorNote"] != "Please revise" || v["submitted"] != false || v["operationId"] != proposalOp || !strings.Contains(fmt.Sprint(v["next"]), "--yes") {
		t.Fatalf("preview: %v %+v", v, *got)
	}
	v = runProposal(t, append(args, "--yes"))
	if len(*got) != 7 || v["proposalId"] != "proposal-1" || v["status"] != "pending" || v["submitted"] != true || v["operationId"] != proposalOp {
		t.Fatalf("result: %v %+v", v, *got)
	}
	b := (*got)[6].body
	if len(b) != 7 || b["cardId"] != float64(123456) || b["action"] != "make_private" || b["reason"] != "Staff only" || b["authorNote"] != "Please revise" || b["expectedVersion"] != "v4" || b["expectedEpoch"] != float64(0) || b["operationId"] != proposalOp {
		t.Fatalf("body %+v", b)
	}
}

func TestReviewProposeExistingNeverResubmits(t *testing.T) {
	for _, status := range []string{"pending", "applying"} {
		for _, action := range []string{"make_private", "delete"} {
			linked := strings.ReplaceAll(strings.ReplaceAll(proposalReply, "pending", status), "make_private", action)
			view := `{"cardId":123456,"availability":"unavailable","actions":[],"proposal":` + linked + `}`
			args, got := proposalFixture(t, proposalCard, view, 500, "")
			for _, flags := range [][]string{nil, {"--yes", "--operation-id", proposalOp}} {
				v := runProposal(t, append(args, flags...))
				if v["hasOpenProposal"] != true || v["status"] != status || v["action"] != action || v["submitted"] != false || v["operationId"] != nil {
					t.Fatalf("existing: %v", v)
				}
			}
			if len(*got) != 6 {
				t.Fatalf("unexpected submission: %+v", *got)
			}
		}
	}
}

func TestReviewProposeDefaultNoteAndRetry(t *testing.T) {
	args, got := proposalFixture(t, proposalCard, proposalView, 201, proposalReply)
	v := runProposal(t, args)
	id, _ := v["operationId"].(string)
	if !validReviewOperationID(id) || !strings.Contains(fmt.Sprint(v["authorSees"]), "default") {
		t.Fatal(v)
	}
	for i := 0; i < 2; i++ {
		v = runProposal(t, append(args, "--yes", "--operation-id", id))
		b := (*got)[len(*got)-1].body
		if b["authorNote"] != "" || b["operationId"] != id || v["proposalId"] != "proposal-1" {
			t.Fatalf("retry: %v %+v", v, b)
		}
	}
}

func TestReviewProposeRefusals(t *testing.T) {
	for _, tc := range []struct {
		card, view  string
		status      int
		reply, want string
		requests    int
	}{
		{strings.Replace(proposalCard, "approved", "unshared", 1), `{"cardId":123456,"actions":[]}`, 500, "", "already private", 3},
		{strings.Replace(proposalCard, "false", "true", 1), `{"cardId":123456,"actions":[]}`, 500, "", "already", 3},
		{strings.Replace(proposalCard, "true", "false", 1), proposalView, 500, "", "own card", 2},
		{proposalCard, strings.Replace(proposalView, "123456", "234567", 1), 500, "", "card", 3},
		{proposalCard, strings.Replace(proposalView, "v4", "v5", 1), 500, "", "version", 3},
		{proposalCard, strings.Replace(proposalView, `"expectedEpoch":0,`, "", 1), 500, "", "epoch", 3},
		{proposalCard, strings.Replace(proposalView, `"make_private",`, "", 1), 500, "", "unavailable", 3},
		{proposalCard, strings.Replace(proposalView, "available", "unavailable", 1), 500, "", "unavailable", 3},
		{proposalCard, proposalView, 403, `{"error":"forbidden","detail":"SECRET"}`, "reviewer", 4},
		{proposalCard, proposalView, 409, `{"error":"moderation_conflict"}`, "conflict", 4},
		{proposalCard, proposalView, 201, `{}`, "confirm", 4},
	} {
		args, got := proposalFixture(t, tc.card, tc.view, tc.status, tc.reply)
		out, stderr, err := runCLI(t, append(args, "--yes")...)
		if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(out+stderr+err.Error(), "SECRET") || len(*got) != tc.requests {
			t.Errorf("wanted %q: %v, %s, %+v", tc.want, err, out, *got)
		}
	}
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	for _, tc := range []struct {
		status      int
		reply, want string
	}{{403, `{"error":"not a reviewer"}`, "reviewer"}, {200, `{"moderationV2":false}`, "unavailable"}} {
		srv, got := reviewAIServer(t, tc.status, tc.reply)
		if _, _, err := runCLI(t, reviewAIArgs(srv, cfg, "review", "propose", "123456", "--action", "make_private", "--reason", "test", "--yes")...); err == nil || !strings.Contains(err.Error(), tc.want) || len(*got) != 1 {
			t.Fatalf("permission/mode: %v %+v", err, *got)
		}
	}
}

func TestReviewProposeInput(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	srv, got := reviewAIServer(t, 200, "")
	for _, args := range [][]string{{"123456"}, {"123456", "--reason", "test", "--action", "delete"}, {"123456", "--reason", " ", "--action", "make_private"}, {"123456", "--reason", strings.Repeat("🌙", 501), "--action", "make_private"}, {"123456", "--reason", "test", "--action", "make_private", "--author-note", strings.Repeat("a", 201)}, {"../2", "--reason", "test", "--action", "make_private"}, {"123456", "--reason", "test", "--action", "make_private", "--operation-id", "bad"}} {
		if _, _, err := runCLI(t, reviewAIArgs(srv, cfg, append([]string{"review", "propose"}, args...)...)...); err == nil || len(*got) != 0 {
			t.Fatalf("bad input: %v, %+v", err, *got)
		}
	}
	if _, _, err := runCLI(t, reviewAIArgs(srv, cfg, "review", "suspend", "123456", "--reason", "test", "--yes")...); err == nil || len(*got) != 0 {
		t.Fatalf("legacy command still active: %v %+v", err, *got)
	}
}

func TestReviewProposePinsPreview(t *testing.T) {
	args, got := proposalFixture(t, proposalCard, proposalView, 201, proposalReply)
	for _, flags := range [][]string{{"--expected-version", "v3", "--expected-epoch", "0"}, {"--expected-version", "v4", "--expected-epoch", "1"}} {
		_, _, err := runCLI(t, append(append(args, "--yes"), flags...)...)
		if err == nil || !strings.Contains(err.Error(), "changed") {
			t.Errorf("stale preview: %v", err)
		}
	}
	v := runProposal(t, append(args, "--yes", "--expected-version", "v4", "--expected-epoch", "0"))
	if len(*got) != 10 || v["submitted"] != true {
		t.Fatalf("requests: %+v", *got)
	}
}

func TestReviewProposeUnlistedAndMaskedNote(t *testing.T) {
	args, _ := proposalFixture(t, strings.Replace(proposalCard, "approved", "unlisted", 1), proposalView, 201, proposalReply)
	v := runProposal(t, append(args, "--author-note", "https://img.invalid/SECRET.png"))
	if v["public"] != false || !strings.Contains(fmt.Sprint(v["authorSees"]), "original") {
		t.Fatal(v)
	}
}

func TestReviewProposeHiddenApplying(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("unexpected %s %s", r.Method, r.URL)
		}
		switch r.URL.Path {
		case "/v1/moderation/capabilities":
			io.WriteString(w, `{"moderationV2":true}`)
		case "/v1/moderation/cards/123456":
			io.WriteString(w, proposalCard)
		case "/v1/moderation/cards/123456/detail":
			w.WriteHeader(404)
			io.WriteString(w, `{"error":"not_found"}`)
		case "/v1/moderation/proposals":
			if r.URL.Query().Get("q") != "123456" {
				t.Errorf("missing filter %s", r.URL)
			}
			if r.URL.Query().Get("cursor") == "" {
				io.WriteString(w, `{"items":[{"cardId":234567,"id":"SECRET","status":"pending","action":"delete"}],"nextCursor":"1:next"}`)
			} else {
				io.WriteString(w, `{"items":[{"cardId":123456,"id":"p2","action":"delete","status":"applying","reason":"SECRET"}]}`)
			}
		default:
			t.Errorf("unexpected %s", r.URL)
		}
	}))
	t.Cleanup(srv.Close)
	v := runProposal(t, reviewAIArgs(srv, cfg, "review", "propose", "123456", "--action", "make_private", "--reason", "test", "--yes"))
	if v["status"] != "applying" || v["submitted"] != false || v["proposalId"] != "p2" {
		t.Fatal(v)
	}
}
