package cli

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/auth"
)

func TestUpdateReviewUsesSignedInReviewerEndpoints(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	t.Setenv(EnvReviewKey, "review-key-must-not-replace-reviewer-sign-in")

	const id = "submission/1"
	const path = "/v1/review/submission%2F1"
	cases := []struct {
		args []string
		want reviewAIRequest
	}{
		{[]string{"queue"}, reviewAIRequest{method: http.MethodGet, path: "/v1/review/queue", query: map[string][]string{"tab": {"updates"}}}},
		{[]string{"claim", id}, reviewAIRequest{method: http.MethodPost, path: path + "/claim"}},
		{[]string{"approve", id, "--generation", "claim-1"}, reviewAIRequest{method: http.MethodPost, path: path + "/stamp",
			body: map[string]any{"generation": "claim-1", "finalSource": "human_no_ai", "verdict": "approve"}}},
		{[]string{"approve", id, "--generation", "claim-1", "--not-game", "Interactive fiction."}, reviewAIRequest{method: http.MethodPost, path: path + "/stamp",
			body: map[string]any{"generation": "claim-1", "finalSource": "human_no_ai", "verdict": "approve", "gameSkipReason": "Interactive fiction."}}},
		{[]string{"reject", id, "--generation", "claim-1", "--reason", "opening.no_reply_hook", "--reason", "other", "--note", "Add an opening hook."}, reviewAIRequest{method: http.MethodPost, path: path + "/stamp",
			body: map[string]any{"generation": "claim-1", "finalSource": "human_no_ai", "verdict": "reject", "reasons": []any{"opening.no_reply_hook", "other"}, "note": "Add an opening hook."}}},
	}
	for _, tc := range cases {
		t.Run(tc.args[0], func(t *testing.T) {
			srv, got := reviewAIServer(t, 200, `{"id":"submission/1","generation":"claim-1"}`)
			args := append([]string{"review", "updates"}, tc.args...)
			if _, _, err := runCLI(t, reviewAIArgs(srv, cfg, args...)...); err != nil {
				t.Fatal(err)
			}
			requests := *got
			if tc.want.path == path+"/stamp" {
				if len(requests) != 2 || requests[0].method != http.MethodGet || requests[0].path != path+"/detail" {
					t.Fatalf("decision requests = %+v", requests)
				}
				requests = requests[1:]
			}
			if len(requests) != 1 {
				t.Fatalf("requests = %+v", requests)
			}
			req := requests[0]
			if req.method != tc.want.method || req.path != tc.want.path || !maps.EqualFunc(req.query, tc.want.query, slices.Equal[[]string]) || !reflect.DeepEqual(req.body, tc.want.body) {
				t.Fatalf("request = %+v, want %+v", req, tc.want)
			}
		})
	}
}

func TestUpdateReviewShowIncludesDiffSummary(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	cases := []struct {
		name, diffReply, wantDiff string
		card                      string
		status                    int
	}{
		{"ready", `{"state":"ready","baseKind":"approved","diff":{"summary":{"opening":{"changed":true}},"fields":[{"before":"previous version"}]}}`,
			`{"state":"ready","baseKind":"approved","summary":{"opening":{"changed":true}},"fields":[{"before":"previous version"}]}`, `{"updateKind":"major","updateNote":"Adds a new ending."}`, http.StatusOK},
		{"no baseline", `{"state":"no_base"}`, `{"state":"no_base"}`, `{"updateKind":"minor"}`, http.StatusOK},
		{"age restricted baseline", `{"error":"age_verification_required"}`, `{"state":"unavailable","error":"age_verification_required"}`, "{}", http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got []reviewAIRequest
			fakeDetail := `{"submission":{"id":"submission-1","claimGeneration":"claim-1"},"detail":{"document":{"roleName":"Example","roleReadme":"## Start","readmeMedia":{"roleReadme":{"imageCount":0,"externalLinks":[]}}}},"card":` + tc.card + "}"
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer tok" {
					t.Error("missing reviewer bearer")
				}
				got = append(got, reviewAIRequest{method: r.Method, path: r.URL.EscapedPath(), query: r.URL.Query()})
				if strings.HasSuffix(r.URL.Path, "/detail") {
					_, _ = w.Write([]byte(fakeDetail))
					return
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.diffReply))
			}))
			t.Cleanup(srv.Close)
			out, _, err := runCLI(t, reviewAIArgs(srv, cfg, "review", "updates", "show", "submission-1")...)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 2 {
				t.Fatalf("requests = %+v", got)
			}
			for i, suffix := range []string{"detail", "diff"} {
				req := (got)[i]
				if req.method != http.MethodGet || req.path != "/v1/review/submission-1/"+suffix || len(req.query) != 0 || req.body != nil {
					t.Fatalf("unexpected request %+v", req)
				}
			}
			want := strings.TrimSuffix(fakeDetail, "}") + `,"diff":` + tc.wantDiff + "}"
			var value, expected map[string]any
			if err := json.Unmarshal([]byte(out), &value); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(want), &expected); err != nil {
				t.Fatal(err)
			}
			delete(value, "reviewCategory")
			delete(value, "reviewStandard")
			if !reflect.DeepEqual(value, expected) {
				t.Fatalf("output = %s, want %s", out, want)
			}
		})
	}
}

func TestReviewerCategoryRoutes(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	for _, category := range []string{"manual", "entries"} {
		for _, tc := range []struct {
			args         []string
			method, path string
		}{
			{[]string{"queue"}, http.MethodGet, "/v1/review/queue"},
			{[]string{"claim", "id"}, http.MethodPost, "/v1/review/id/claim"},
			{[]string{"approve", "id", "--generation", "g"}, http.MethodPost, "/v1/review/id/stamp"},
			{[]string{"reject", "id", "--generation", "g", "--reason", "other", "--note", "Explanation."}, http.MethodPost, "/v1/review/id/stamp"},
		} {
			t.Run(category+"/"+tc.args[0], func(t *testing.T) {
				reply := `{"manualReview":{"transferId":"transfer"}}`
				if category == "entries" {
					reply = `{"submission":{"event":{"id":"spring"}}}`
				}
				srv, got := reviewAIServer(t, 200, reply)
				args := append([]string{"review", category}, tc.args...)
				if _, _, err := runCLI(t, reviewAIArgs(srv, cfg, args...)...); err != nil {
					t.Fatal(err)
				}
				var query map[string][]string
				if tc.args[0] == "queue" {
					query = map[string][]string{"tab": {category}}
				}
				requests := *got
				if strings.HasSuffix(tc.path, "/stamp") {
					if len(requests) != 2 || requests[0].method != http.MethodGet || requests[0].path != "/v1/review/id/detail" || requests[1].body["finalSource"] != "human_no_ai" {
						t.Fatalf("decision requests = %+v", requests)
					}
					requests = requests[1:]
				}
				if len(requests) != 1 || requests[0].method != tc.method || requests[0].path != tc.path || !maps.EqualFunc(requests[0].query, query, slices.Equal[[]string]) {
					t.Fatalf("unexpected requests %+v", *got)
				}
			})
		}
	}
}

func TestReviewerShowLabelsAndReferences(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	for _, tc := range []struct {
		category, detail, event string
		references              []string
	}{
		{"new", `{"submission":{"type":"resubmit","previous":{"status":"rejected","reasons":["other"],"note":"Prior rejection"}},"detail":{"document":{"roleReadme":"Start here"}}}`, "", []string{"resubmit", "Prior rejection", "Start here"}},
		{"manual", `{"submission":{"type":"first"},"manualReview":{"transferId":"t1","by":"Reviewer","at":1,"reason":"Verify originality"},"detail":{"document":{"roleReadmeJa":"旅の始まり"}}}`, "", []string{"Verify originality", "t1", "旅の始まり"}},
		{"entries", `{"submission":{"event":{"id":"spring","title":"Spring","intro":"Localized event requirements."}}}`, `{"event":{"intro":{"en":"Spring rules"}},"entries":[{"name":"unrelated entrant"}]}`, []string{"Spring", "Spring rules", "Localized event requirements.", "/review/events/spring"}},
	} {
		t.Run(tc.category, func(t *testing.T) {
			var paths []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				paths = append(paths, r.URL.RequestURI())
				if r.Header.Get("Authorization") != "Bearer tok" {
					t.Error("missing reviewer bearer")
				}
				if r.URL.Path == "/v1/review/id/detail" {
					_, _ = w.Write([]byte(tc.detail))
					return
				}
				_, _ = w.Write([]byte(tc.event))
			}))
			t.Cleanup(srv.Close)
			out, _, err := runCLI(t, reviewAIArgs(srv, cfg, "review", tc.category, "show", "id")...)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(out, "{\n  \"reviewCategory\": \""+tc.category+"\",\n  \"reviewStandard\": ") {
				t.Fatalf("missing category or standard in %s", out)
			}
			for _, ref := range tc.references {
				if !strings.Contains(out, ref) {
					t.Fatalf("missing %q in %s", ref, out)
				}
			}
			wantPaths := []string{"/v1/review/id/detail"}
			switch tc.category {
			case "new":
				wantPaths[0] += "?lane=new"
			case "entries":
				wantPaths = append(wantPaths, "/v1/review/card-events/spring")
			}
			if !slices.Equal(paths, wantPaths) || strings.Contains(out, "unrelated entrant") {
				t.Fatalf("unexpected paths %v or output %s", paths, out)
			}
		})
	}
}

func TestReviewerReopenRejectionUsesExplanation(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	srv, got := reviewAIServer(t, 200, `{"submission":{"reopen":true}}`)
	if _, _, err := runCLI(t, reviewAIArgs(srv, cfg, "review", "updates", "reject", "id", "--generation", "g", "--note", "Review explanation.")...); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"generation": "g", "verdict": "reject", "note": "Review explanation."}
	if len(*got) != 2 || (*got)[1].path != "/v1/review/id/stamp" || !reflect.DeepEqual((*got)[1].body, want) {
		t.Fatalf("requests = %+v", *got)
	}
}

func TestReviewerNewQueueOmitsFlipDecisions(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	srv, _ := reviewAIServer(t, 200, `{"items":[{"id":"first"},{"id":"resubmit","type":"resubmit"},{"id":"flip","flip":{"mine":true}}],"counts":{"new":2,"entries":1}}`)
	out, _, err := runCLI(t, reviewAIArgs(srv, cfg, "review", "new", "queue")...)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "flip") || !strings.Contains(out, `"resubmit"`) || !strings.Contains(out, `"first"`) {
		t.Fatalf("unexpected queue %s", out)
	}
}

func TestReviewerDecisionRejectsWrongCategory(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	srv, got := reviewAIServer(t, 200, `{"submission":{"type":"first"}}`)
	_, _, err := runCLI(t, reviewAIArgs(srv, cfg, "review", "entries", "approve", "id", "--generation", "g")...)
	if err == nil || !strings.Contains(err.Error(), "did not identify an event") {
		t.Fatalf("wanted wrong-category error, got %v", err)
	}
	if len(*got) != 1 || (*got)[0].path != "/v1/review/id/detail" || (*got)[0].method != http.MethodGet {
		t.Fatalf("requests = %+v", *got)
	}
}

func TestReviewerManualRetriesRecordedApproval(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	srv, got := reviewAIServer(t, 200, `{"submission":{"status":"pending","decided":true,"stampedByMe":true},"manualReview":null}`)
	if _, _, err := runCLI(t, reviewAIArgs(srv, cfg, "review", "manual", "approve", "id", "--generation", "g")...); err != nil {
		t.Fatal(err)
	}
	if len(*got) != 2 || (*got)[1].path != "/v1/review/id/stamp" || (*got)[1].body["generation"] != "g" {
		t.Fatalf("requests = %+v", *got)
	}
}

func TestReviewerUpdatesRejectsUnpublishedResubmission(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	srv, got := reviewAIServer(t, 200, `{"submission":{"type":"resubmit","kind":"first"}}`)
	_, _, err := runCLI(t, reviewAIArgs(srv, cfg, "review", "updates", "approve", "id", "--generation", "g")...)
	if err == nil || !strings.Contains(err.Error(), "Use review new") {
		t.Fatalf("wanted wrong-category error, got %v", err)
	}
	if len(*got) != 1 || (*got)[0].path != "/v1/review/id/detail" || (*got)[0].method != http.MethodGet {
		t.Fatalf("requests = %+v", *got)
	}
}
