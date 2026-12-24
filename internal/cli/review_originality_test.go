package cli

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/hearthroom/cli/internal/api"
	"github.com/hearthroom/cli/internal/auth"
)

// originalityServer answers the two reads of review new originality.
func originalityServer(t *testing.T, report, detail string) (*httptest.Server, *[]string) {
	t.Helper()
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" || r.Header.Get("X-Review-Agent-Key") != "" {
			t.Errorf("%s must use the reviewer's sign-in only", r.URL)
		}
		got = append(got, r.Method+" "+r.URL.RequestURI())
		switch r.URL.Path {
		case "/v1/review/s 1/originality":
			_, _ = w.Write([]byte(report))
		case "/v1/review/s 1/detail":
			_, _ = w.Write([]byte(detail))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &got
}

const (
	originalityRead = "GET /v1/review/s%201/originality"
	detailRead      = "GET /v1/review/s%201/detail"
)

func runNewOriginality(t *testing.T, srv *httptest.Server, extra ...string) (map[string]any, error) {
	t.Helper()
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	t.Setenv(EnvReviewKey, "shadow-review-key-must-not-replace-reviewer-sign-in")
	args := append([]string{"review", "new", "originality", "s 1"}, extra...)
	out, _, err := runCLI(t, reviewAIArgs(srv, cfg, args...)...)
	if err != nil {
		if out != "" {
			t.Fatalf("printed %q with error %v", out, err)
		}
		return nil, err
	}
	var printed map[string]any
	if err := json.Unmarshal([]byte(out), &printed); err != nil {
		t.Fatalf("output %q: %v", out, err)
	}
	return printed, nil
}

// Reading the detail without lane=new keeps the command usable for claimed
// submissions of the other queues, as the report itself is.
// The review page's report marks overlaps as UTF-16 offsets into the setting.
// The command prints the quoted passages, as review originality does.
func TestNewReviewOriginalityQuotesOverlaps(t *testing.T) {
	report := `{"available":true,"similarity":0.42,"units":900,"comparedCards":7,"segments":[[3,5]],"sources":[
		{"cardId":"100123","name":"露娜","status":"removed","firstSeenAt":1700000000000,"earlier":true,"similarity":0.4,"segments":[[3,5],[6,8]]}]}`
	// "😀" takes two UTF-16 units, so 月光 is at 3 and 海邊 at 6.
	detail := `{"submission":{"id":"s 1"},"detail":{"document":{"roleDetailDesc":"夜😀月光，海邊。"}}}`
	want := map[string]any{
		"available": true, "similarity": 0.42, "units": float64(900), "comparedCards": float64(7),
		"sources": []any{map[string]any{
			"cardId": "100123", "name": "露娜", "status": "removed", "earlier": true, "firstSeenAt": float64(1700000000000),
			"similarity": 0.4, "overlapChars": float64(4), "overlap": []any{"月光", "海邊"}, "clipped": false,
		}},
	}
	for _, extra := range [][]string{nil, {"--json"}} {
		srv, got := originalityServer(t, report, detail)
		printed, err := runNewOriginality(t, srv, extra...)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(printed, want) {
			t.Fatalf("%v printed %v, want %v", extra, printed, want)
		}
		if !reflect.DeepEqual(*got, []string{originalityRead, detailRead}) {
			t.Fatalf("requests %v", *got)
		}
	}
}

// All sources share 4,000 characters evenly; overlapChars keeps the full length.
func TestNewReviewOriginalityClipsLongOverlaps(t *testing.T) {
	report := `{"available":true,"similarity":1,"units":3000,"comparedCards":2,"segments":[[0,3000]],"sources":[
		{"cardId":"1","name":"a","status":"approved","firstSeenAt":1,"earlier":true,"similarity":1,"segments":[[0,1500],[1500,3000]]},
		{"cardId":"2","name":"b","status":"pending","firstSeenAt":2,"earlier":false,"similarity":0.6,"segments":[[0,2000]]}]}`
	srv, _ := originalityServer(t, report, `{"detail":{"document":{"roleDetailDesc":"`+strings.Repeat("海", 3000)+`"}}}`)
	printed, err := runNewOriginality(t, srv)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []struct {
		lengths []int
		total   float64
		clipped bool
	}{{[]int{1500, 500}, 3000, true}, {[]int{2000}, 2000, false}} {
		source := printed["sources"].([]any)[i].(map[string]any)
		var lengths []int
		for _, passage := range source["overlap"].([]any) {
			lengths = append(lengths, len([]rune(passage.(string))))
		}
		if !reflect.DeepEqual(lengths, want.lengths) || source["overlapChars"] != want.total || source["clipped"] != want.clipped {
			t.Fatalf("source %d: lengths %v, overlapChars %v, clipped %v", i, lengths, source["overlapChars"], source["clipped"])
		}
	}
}

// Without a source there is nothing to quote, so the setting is not read.
func TestNewReviewOriginalityWithoutSources(t *testing.T) {
	for report, want := range map[string]map[string]any{
		`{"available":false,"reason":"too_short"}`: {"available": false, "reason": "too_short"},
		`{"available":true,"similarity":0,"units":900,"comparedCards":7,"segments":[],"sources":[]}`: {
			"available": true, "similarity": float64(0), "units": float64(900), "comparedCards": float64(7), "sources": []any{}},
	} {
		srv, got := originalityServer(t, report, `{}`)
		printed, err := runNewOriginality(t, srv)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(printed, want) || !reflect.DeepEqual(*got, []string{originalityRead}) {
			t.Fatalf("printed %v after %v", printed, *got)
		}
	}
}

// Offsets that do not fit the setting must not quote the wrong text.
func TestNewReviewOriginalityRejectsMismatchedSetting(t *testing.T) {
	report := `{"available":true,"similarity":1,"units":9,"comparedCards":1,"segments":[],"sources":[
		{"cardId":"1","name":"a","status":"approved","firstSeenAt":1,"earlier":true,"similarity":1,"segments":[[2,9]]}]}`
	for _, detail := range []string{`{"detail":{"document":{"roleDetailDesc":"海邊的家"}}}`, `{"detail":{"document":{}}}`} {
		srv, _ := originalityServer(t, report, detail)
		if _, err := runNewOriginality(t, srv); err == nil || !strings.Contains(err.Error(), "review page") {
			t.Fatalf("error = %v", err)
		}
	}
}

func TestNewReviewOriginalityNeedsClaim(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	srv, got := reviewAIServer(t, 409, `{"error":"claim this submission first"}`)
	_, _, err := runCLI(t, reviewAIArgs(srv, cfg, "review", "new", "originality", "s")...)
	if err == nil || !strings.Contains(err.Error(), "claim this submission first") || len(*got) != 1 {
		t.Fatalf("error = %v, requests = %v", err, *got)
	}
}

// A signed-in reviewer who runs a command of the automated reviewer is told
// what to use instead. Every command that sends the reviewer key is covered.
func TestAgentOnlyCommandsNameReviewerCommand(t *testing.T) {
	cases := []struct {
		args []string
		want []string
	}{
		{[]string{"queue"}, []string{"review new queue", "review updates queue", "review manual queue", "review entries queue"}},
		{[]string{"show", "s"}, []string{"review new claim", "review new show"}},
		{[]string{"originality", "s"}, []string{"review new originality"}},
		{[]string{"author", "s"}, []string{"review new show", "review updates", "authorProfile"}},
		{[]string{"author-cards", "s"}, []string{"no command", "review page"}},
		{[]string{"card", "100123"}, []string{"card view"}},
		{[]string{"author-note", "s"}, []string{"no command", "review page"}},
		{[]string{"author-note", "s", "--set", "n"}, []string{"no command", "review page"}},
		{[]string{"suggest", "s", "--criteria", "v1", "--model", "m", "--verdict", "pass"}, []string{"review new approve", "review new reject"}},
		{[]string{"tag", "s", "--criteria", "v1", "--model", "m"}, []string{"no command"}},
	}
	covered := map[string]bool{}
	for _, tc := range cases {
		covered[tc.args[0]] = true
		cfg := authTestEnv(t)
		t.Setenv(auth.EnvToken, "tok")
		srv, _ := reviewAIServer(t, 403, `{"error":"review_agent_only"}`)
		_, _, err := runCLI(t, reviewAIArgs(srv, cfg, append([]string{"review"}, tc.args...)...)...)
		if err == nil {
			t.Fatalf("%v succeeded", tc.args)
		}
		for _, want := range append(tc.want, "403 review_agent_only", "automated reviewer") {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%v: %q does not mention %q", tc.args, err, want)
			}
		}
		// Scripts keep the status and code.
		var remote *api.Error
		if !errors.As(err, &remote) || remote.Status != 403 || remote.Code != "review_agent_only" {
			t.Errorf("%v lost the server error: %v", tc.args, err)
		}
	}
	for name := range agentOnlyAdvice {
		if !covered[name] {
			t.Errorf("no case for review %s", name)
		}
	}
	// Every command named in a hint exists.
	app, _, _ := testApp()
	root := app.rootCommand()
	for _, path := range [][]string{
		{"review", "new", "queue"}, {"review", "updates", "queue"}, {"review", "manual", "queue"}, {"review", "entries", "queue"},
		{"review", "new", "claim"}, {"review", "new", "show"}, {"review", "new", "originality"},
		{"review", "new", "approve"}, {"review", "new", "reject"}, {"card", "view"},
	} {
		if cmd, rest, err := root.Find(path); err != nil || len(rest) != 0 || cmd.CommandPath() != "hearthroom "+strings.Join(path, " ") {
			t.Errorf("%v is not a command", path)
		}
	}
}

func TestOtherReviewErrorsStayUnchanged(t *testing.T) {
	for _, tc := range []struct {
		status int
		code   string
	}{{403, "reviewer only"}, {401, "review_agent_only"}} {
		cfg := authTestEnv(t)
		t.Setenv(auth.EnvToken, "tok")
		srv, _ := reviewAIServer(t, tc.status, `{"error":"`+tc.code+`"}`)
		_, _, err := runCLI(t, reviewAIArgs(srv, cfg, "review", "originality", "s")...)
		if err == nil || strings.Contains(err.Error(), "review new") {
			t.Fatalf("error = %v", err)
		}
	}
}

func TestAgentOnlyHintInBothOutputs(t *testing.T) {
	err := agentOnlyHint(&cobra.Command{Use: "originality"}, &api.Error{Status: 403, Code: "review_agent_only"})
	app, out, errOut := testApp()
	if code := app.Out.Fail(err); code != 1 || !strings.Contains(errOut.String(), "review new originality") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	app.Out.JSON = true
	app.Out.Fail(err)
	var printed struct {
		Error  string `json:"error"`
		Detail struct {
			Status int    `json:"status"`
			Code   string `json:"code"`
		} `json:"detail"`
	}
	if e := json.Unmarshal(out.Bytes(), &printed); e != nil || !strings.Contains(printed.Error, "review new originality") || printed.Detail.Status != 403 || printed.Detail.Code != "review_agent_only" {
		t.Fatalf("json %q: %v", out, e)
	}
}
