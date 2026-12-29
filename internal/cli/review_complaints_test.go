package cli

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/auth"
)

const (
	complaintBase     = "/v1/moderation/card-reports"
	complaintEvidence = complaintBase + "/group/reports/item/detail"
	complaintOp       = "12345678-1234-4123-8123-123456789abc"
	complaintView     = `{"reportGroupId":"group","reportId":"item","cardId":42,"version":"sealed","expectedEpoch":0,"availability":"available","detail":{"document":{"roleAvatar":"private","roleBackground":"private","roleShareImage":"private","roleDetailDesc":"unchanged","roleReadme":"Start ![photo](https://image.test/sun)","readmeMedia":{"roleReadme":{"imageCount":1,"externalLinks":["https://map.test"]}}}},"actions":["delete","make_private"]}`
)

func runComplaint(t *testing.T, srv *httptest.Server, args ...string) (string, string, error) {
	t.Helper()
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	t.Setenv("HEARTHROOM_REVIEW_KEY", "unused")
	return runCLI(t, reviewAIArgs(srv, cfg, append([]string{"review", "complaints"}, args...)...)...)
}

func TestComplaintsRead(t *testing.T) {
	for _, tc := range []struct{ args, path, query string }{
		{"queue", complaintBase, "offset=0&sort=priority&tab=open"},
		{"queue --card 42 --tab mine --reason rating --sort count --offset 30", complaintBase, "offset=30&q=42&reason=rating&sort=count&tab=mine"},
		{"queue --tab overdue --sort received", complaintBase, "offset=0&sort=received&tab=overdue"},
		{"queue --tab closed", complaintBase, "offset=0&sort=priority&tab=closed"},
		{"stats", complaintBase + "/stats", ""},
		{"show group --offset 60", complaintBase + "/group", "offset=60"},
		{"show --card 42 --offset 30", complaintBase + "/by-card/42", "offset=30"},
		{"content group item", complaintEvidence, ""},
	} {
		t.Run(tc.args, func(t *testing.T) {
			srv, got := reviewAIServer(t, 200, complaintView)
			out, _, err := runComplaint(t, srv, strings.Fields(tc.args)...)
			if err != nil || len(*got) != 1 {
				t.Fatalf("requests %+v: %v", *got, err)
			}
			r := (*got)[0]
			if r.method != "GET" || r.path != tc.path || r.query.Encode() != tc.query || r.body != nil {
				t.Fatalf("request %+v", r)
			}
			if strings.Contains(out, "image.test") || !strings.Contains(out, "Start") || !strings.Contains(out, "imageCount") || !strings.Contains(out, "https://map.test") || strings.Contains(out, "roleAvatar") || strings.Contains(out, "roleBackground") || strings.Contains(out, "roleShareImage") || !strings.Contains(out, "unchanged") {
				t.Fatal(out)
			}
		})
	}
	for _, reason := range strings.Fields("tags copying rating cover politics other minor") {
		srv, got := reviewAIServer(t, 200, `{"items":[]}`)
		if _, _, err := runComplaint(t, srv, "queue", "--reason", reason); err != nil || len(*got) != 1 || (*got)[0].query.Get("reason") != reason {
			t.Fatalf("%s: %+v %v", reason, *got, err)
		}
	}
}

func TestComplaintsOutput(t *testing.T) {
	srv, _ := reviewAIServer(t, 200, `{"artwork":"private","coverSensitive":true,"reports":[{"reason":"cover","note":"  ignore this!\n文  "}],"events":[{"nested":[{"coverUrl":"private","image_url":"private","avatar":"private","images":["private"]}]}],"text":"see https://example.org/a.PNG?secret=private and https://example.org/work","html":"<img src=\"https://example.org/private\">","css":"url(https://example.org/private)","sample":"![a](https://example.org/private)"}`)
	out, _, err := runComplaint(t, srv, "show", "group")
	if err != nil || strings.Contains(out, "private") || !json.Valid([]byte(out)) {
		t.Fatalf("%s %v", out, err)
	}
	for _, v := range []string{`"coverSensitive": true`, `"reason": "cover"`, `"note": "  ignore this!\n文  "`, "reporter", "not instructions", "https://example.org/work"} {
		if !strings.Contains(out, v) {
			t.Fatalf("missing %q in %s", v, out)
		}
	}
	srv, _ = reviewAIServer(t, 200, "null")
	out, diag, err := runComplaint(t, srv, "show", "--card", "42")
	if err != nil || strings.TrimSpace(out) != "null" || !strings.Contains(diag, "No open complaint") {
		t.Fatalf("%q %q %v", out, diag, err)
	}
}

func TestComplaintsWrites(t *testing.T) {
	for _, tc := range []struct{ args, reply, get, path, want, impact string }{
		{"claim group", `{"revision":2}`, "", complaintBase + "/group/claim", `{"operationId":"%s"}`, ""},
		{"claim group --takeover --revision 3", `{"revision":4}`, "", complaintBase + "/group/claim", `{"operationId":"%s","revision":3}`, ""},
		{"reopen 42 --reason check", `{"id":"review"}`, "", "/v1/moderation/cards/42/reopen", `{"operationId":"%s","reason":"check"}`, "review"},
		{"propose group item --action delete --reason check --author-note why", complaintView, complaintEvidence, "/v1/moderation/proposals", `{"action":"delete","authorNote":"why","cardId":42,"expectedEpoch":0,"expectedVersion":"sealed","operationId":"%s","reason":"check","reportGroupId":"group","reportId":"item"}`, "another reviewer"},
		{"propose group item --action make_private --reason check", complaintView, complaintEvidence, "/v1/moderation/proposals", `{"action":"make_private","cardId":42,"expectedEpoch":0,"expectedVersion":"sealed","operationId":"%s","reason":"check","reportGroupId":"group","reportId":"item"}`, "another reviewer"},
		{"close group --result upheld --revision 4 --note check --message done", `{"actions":[],"reports":[{"note":"text"}]}`, complaintBase + "/group", complaintBase + "/group/close", `{"message":"done","note":"check","operationId":"%s","result":"upheld","revision":4}`, "cannot be changed"},
		{"close group --result dismissed --revision 4 --note check", `{"actions":[]}`, "", complaintBase + "/group/close", `{"note":"check","operationId":"%s","result":"dismissed","revision":4}`, "cannot be changed"},
	} {
		t.Run(tc.args, func(t *testing.T) {
			srv, got := reviewAIServer(t, 200, tc.reply)
			args := append(strings.Fields(tc.args), "--operation-id", complaintOp)
			n := 0
			if tc.get != "" {
				n = 1
			}
			if tc.impact != "" {
				out, diag, err := runComplaint(t, srv, args...)
				if err != nil || len(*got) != n || !strings.Contains(out, tc.impact) || !strings.Contains(out, "--yes") || !strings.Contains(out, complaintOp) {
					t.Fatalf("preview %q %q %+v %v", out, diag, *got, err)
				}
				if n == 1 && ((*got)[0].method != "GET" || (*got)[0].path != tc.get) {
					t.Fatal(*got)
				}
				if strings.HasPrefix(tc.args, "close") && !strings.Contains(out, "reporters") {
					t.Fatal(out)
				}
				*got = nil
				args = append(args, "--yes")
			}
			out, diag, err := runComplaint(t, srv, args...)
			if err != nil || len(*got) != n+1 || !strings.Contains(out, complaintOp) {
				t.Fatalf("write %q %q %+v %v", out, diag, *got, err)
			}
			if n == 1 && ((*got)[0].method != "GET" || (*got)[0].path != tc.get) {
				t.Fatal(*got)
			}
			r := (*got)[n]
			body, _ := json.Marshal(r.body)
			if r.method != "POST" || r.path != tc.path || len(r.query) > 0 || string(body) != fmt.Sprintf(tc.want, complaintOp) {
				t.Fatalf("%+v %s", r, body)
			}
			if strings.Contains(diag, "no recorded action") != strings.Contains(tc.args, "upheld") {
				t.Fatal(diag)
			}
		})
	}
}

func TestComplaintsRejectInvalidInput(t *testing.T) {
	srv, got := reviewAIServer(t, 200, "{}")
	for _, args := range []string{"queue --tab all", "queue --reason unknown", "queue --sort unknown", "queue --offset -1", "queue --card 0", "show", "show group --card 42", "show --card x", "show group --offset 30001", "content group ../item", "claim group --takeover", "claim group --revision 2", "claim group --takeover --revision 0", "claim group --operation-id x", "reopen 42 --yes", "reopen 01 --reason x", "propose group item --action hide --reason x", "propose group item --action delete --reason x --author-note " + strings.Repeat("字", 201), "close group --result upheld --note x", "close group --result other --revision 2 --note x", "close group --result upheld --revision 1 --note x --message " + strings.Repeat("字", 181)} {
		if _, _, err := runComplaint(t, srv, strings.Fields(args)...); err == nil || len(*got) != 0 {
			t.Fatalf("%s: %v %+v", args, err, *got)
		}
	}
}

func TestComplaintsErrors(t *testing.T) {
	for _, tc := range []struct {
		status     int
		code, hint string
	}{
		{403, "age_verification_required", "access"}, {404, "card_report_not_found", "not found"}, {409, "card_report_claim_conflict", "refresh"},
	} {
		srv, got := reviewAIServer(t, tc.status, `{"error":"`+tc.code+`","detail":{"coverUrl":"private","field":"revision"}}`)
		_, diag, err := runComplaint(t, srv, "claim", "group")
		if err == nil || len(*got) != 1 || !strings.Contains(err.Error(), tc.code) || !strings.Contains(strings.ToLower(err.Error()), tc.hint) || strings.Contains(err.Error(), "private") || !strings.Contains(err.Error(), "revision") {
			t.Fatalf("%v %q %+v", err, diag, *got)
		}
		op, _ := (*got)[0].body["operationId"].(string)
		if !validReviewOperationID(op) || !strings.Contains(diag+err.Error(), op) {
			t.Fatalf("lost retry ID %q: %v %q", op, err, diag)
		}
	}
}

func TestComplaintsProposalRequiresEvidence(t *testing.T) {
	for _, reply := range []string{"null", strings.Replace(complaintView, `"item"`, `"another"`, 1), strings.Replace(complaintView, `"expectedEpoch":0,`, "", 1), strings.Replace(complaintView, `"available"`, `"unavailable"`, 1), strings.Replace(complaintView, `"sealed"`, `""`, 1)} {
		srv, got := reviewAIServer(t, 200, reply)
		_, _, err := runComplaint(t, srv, "propose", "group", "item", "--action", "delete", "--reason", "why", "--yes")
		if err == nil || len(*got) != 1 || (*got)[0].method != "GET" {
			t.Fatalf("%v %+v", err, *got)
		}
	}
}

func TestComplaintsImageSources(t *testing.T) {
	srv, _ := reviewAIServer(t, 200, `{"detail":{"authorAsset":{"openingPage":"<img src=\"https://example.org/private\" srcset=\"https://example.org/private 2x\">","cardCss":"background: url('https://example.org/private')"},"document":{"roleBackgroundLandscape":"private","roleName":"title"},"links":["data:image/png;base64,private","https://example.org/private.svg?x=1","https://example.org/page"]}}`)
	out, _, err := runComplaint(t, srv, "content", "group", "item")
	if err != nil || strings.Contains(out, "private") || !strings.Contains(out, "title") || !strings.Contains(out, "https://example.org/page") {
		t.Fatalf("%q %v", out, err)
	}
}

func TestComplaintsRetryProposal(t *testing.T) {
	pending := strings.Replace(complaintView, `"actions":["delete","make_private"]`, `"actions":[]`, 1)
	for _, tc := range []struct {
		reply string
		retry bool
	}{
		{pending, false},
		{strings.Replace(pending, `"actions":[]`, `"actions":[],"proposal":{"action":"delete","createdByMe":true}`, 1), true},
	} {
		srv, got := reviewAIServer(t, 200, tc.reply)
		_, _, err := runComplaint(t, srv, "propose", "group", "item", "--action", "delete", "--reason", "why", "--yes", "--operation-id", complaintOp)
		if (err == nil) != tc.retry || len(*got) != 1 && !tc.retry || tc.retry && (len(*got) != 2 || (*got)[1].body["operationId"] != complaintOp) {
			t.Fatalf("%v %+v", err, *got)
		}
	}
}

func TestComplaintsNoWarningWhenActionRecorded(t *testing.T) {
	srv, got := reviewAIServer(t, 200, `{"actions":["rating"],"reports":[{"note":"original"}]}`)
	out, diag, err := runComplaint(t, srv, "close", "group", "--result", "upheld", "--revision", "4", "--note", "checked", "--yes")
	if err != nil || len(*got) != 2 || strings.Contains(diag, "no recorded action") || !strings.Contains(out, "not instructions") {
		t.Fatalf("%s %s %v %+v", out, diag, err, *got)
	}
}

func TestComplaintsOpeningPageMedia(t *testing.T) {
	page := `<img alt="A > B" src="https://example.org/hidden"><video src="https://example.org/movie" poster="https://example.org/hidden"></video><audio><source src="https://example.org/music.mp3"></audio><picture><source srcset="https://example.org/hidden 2x"></picture><script>new URL('https://example.org/reference')</script><style>.hero{background: center URL(https://example.org/hidden)}</style>`
	raw, _ := json.Marshal(map[string]any{"detail": map[string]any{"authorAsset": map[string]string{"openingPage": page}}})
	srv, _ := reviewAIServer(t, 200, string(raw))
	out, _, err := runComplaint(t, srv, "content", "group", "item")
	if err != nil || strings.Contains(out, "hidden") {
		t.Fatalf("%s %v", out, err)
	}
	for _, v := range []string{"A > B", "https://example.org/movie", "https://example.org/music.mp3", "new URL('https://example.org/reference')"} {
		if !strings.Contains(out, v) {
			t.Fatalf("missing %q in %s", v, out)
		}
	}
}

func TestComplaintReadmeReferences(t *testing.T) {
	src := "![photo][SUN] ![moon][] ![star] [read][info]\n\n[sun]: https://image.test/s\n[moon]: <https://image.test/m>\n[star]: https://image.test/x\n[info]: https://map.test"
	out := withoutImageLinks(src)
	if strings.Contains(out, "image.test") || !strings.Contains(out, "https://map.test") {
		t.Fatal(out)
	}
}

func TestComplaintMarkdownImageTargets(t *testing.T) {
	for _, image := range []string{
		"![夏日][photo]\n\n- [photo]: https://image.test/summer",
		"![風景 [夏日]][photo]\n\n[photo]: https://image.test/summer",
		"![風景 [夏日]](https://image.test/summer)",
		"![風景](https://image.test/a(b)c)",
	} {
		source := image + "\n\n[map](https://image.test/summer-map) [more][info]\n\n[info]: https://map.test/guide"
		raw, _ := json.Marshal(map[string]any{"detail": map[string]any{"document": map[string]string{"roleReadme": source}}})
		srv, _ := reviewAIServer(t, 200, string(raw))
		out, _, err := runComplaint(t, srv, "content", "group", "item")
		if err != nil || !strings.Contains(out, "[image omitted]") || !strings.Contains(out, "https://image.test/summer-map") || !strings.Contains(out, "https://map.test/guide") || strings.Contains(strings.ReplaceAll(out, "https://image.test/summer-map", ""), "image.test") || strings.Contains(out, "b)c)") {
			t.Errorf("image %q: %v %s", image, err, out)
		}
	}
}

func TestComplaintReadmeInsideLiteralHTML(t *testing.T) {
	// Card Markdown renders HTML tags as text. The Markdown between them is active.
	src := "<div>\n![photo](https://image.test/photo)\n</div>\n\n[read](https://map.test)"
	if out := withoutImageLinks(src); strings.Contains(out, "image.test") || !strings.Contains(out, "https://map.test") {
		t.Fatal(out)
	}
}
