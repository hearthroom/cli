package cli

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/hearthroom/cli/internal/api"
	"github.com/hearthroom/cli/internal/auth"
	"github.com/hearthroom/cli/internal/card"
	"github.com/hearthroom/cli/internal/output"
)

func TestSubmitExplainsConfirmedFailureInTerminalLanguage(t *testing.T) {
	cases := []struct {
		locale  string
		message string
	}{
		{"zh_TW.UTF-8", "這次沒有送出，請重新送審。"},
		{"zh_CN.UTF-8", "这次没有送出，请重新提交审核。"},
		{"en_US.UTF-8", "Your card wasn't submitted. Please submit it for review again."},
		{"ja_JP.UTF-8", "審査に提出できませんでした。もう一度提出してください。"},
		{"ko_KR.UTF-8", "심사 요청을 보내지 못했어요. 다시 제출해 주세요."},
	}
	for _, tc := range cases {
		t.Run(tc.locale, func(t *testing.T) {
			t.Setenv("LC_ALL", tc.locale)
			remote := &api.Error{
				Status:   http.StatusServiceUnavailable,
				Code:     "visibility_sync_pending",
				Envelope: json.RawMessage(`{"error":"visibility_sync_pending","reason":"submission_not_sent"}`),
			}
			got := submitError(remote, ".")
			if got.Error() != tc.message || !errors.Is(got, remote) {
				t.Fatalf("got %q, want %q with original API error", got, tc.message)
			}
			remote.Envelope = json.RawMessage(`{"error":"visibility_sync_pending","operation":{"state":"pending"}}`)
			if got := submitError(remote, "."); got != remote {
				t.Fatalf("uncertain result lost its original error: %v", got)
			}
		})
	}
}

func TestSubmitReportsLockedR18Rating(t *testing.T) {
	t.Setenv("LC_ALL", "zh_TW.UTF-8")
	for _, tc := range []struct{ reason, message string }{
		{"reviewer", "分級已由審核調整，無法調低"},
		{"author", "設為 R18 後無法調低"},
	} {
		remote := &api.Error{
			Status: http.StatusConflict, Code: "rating_r18_locked",
			Envelope: json.RawMessage(`{"error":"rating_r18_locked","reason":"` + tc.reason + `","message":` + strconv.Quote(tc.message) + `}`),
		}
		err := submitError(remote, ".")
		if err.Error() != tc.message || !errors.Is(err, remote) {
			t.Fatalf("got %q, want %q with original API error", err, tc.message)
		}
	}
}

// The site says what to do when a card cannot be submitted as it is. The author reads that sentence,
// not the JSON around it; --json still has the reason. Older sites send no hint.
func TestSubmitShowsTheSitesHintForARestrictedCard(t *testing.T) {
	hint := "Set the card public instead (hearthroom card visibility set public)."
	remote := &api.Error{Status: http.StatusConflict, Code: "visibility_restricted",
		Detail: map[string]any{"reason": "approved_content_unchanged", "hint": hint}}
	err := submitError(remote, ".")
	var exit *output.ExitError
	if err.Error() != hint || !errors.As(err, &exit) || exit.Code != 2 {
		t.Fatalf("got %#v", err)
	}
	var detail output.Detailer
	if !errors.As(err, &detail) || !strings.Contains(fmt.Sprint(detail.ErrorDetail()), "approved_content_unchanged") {
		t.Fatalf("--json lost the reason: %v", err)
	}
	for _, detail := range []any{nil, "restricted", map[string]any{"reason": "restricted"}} {
		remote := &api.Error{Status: http.StatusConflict, Code: "visibility_restricted", Detail: detail}
		if got := submitError(remote, "."); got != error(remote) {
			t.Fatalf("without a hint the error changed: %v", got)
		}
	}
}

// ratingSite fakes the community site's rating endpoints and POST /v1/cards.
// cardReplies is consumed in order, one status per submit; the last repeats.
type ratingSite struct {
	mu          sync.Mutex
	notice      string
	evaluated   int
	drafts      []map[string]any
	submits     []map[string]any
	auths       []string
	cardReplies []int
	listed      bool
	operation   string // state of every earlier submission; "" = pending when it was sent here, else unknown
	submission  string // review status in the reply; "" = pending
	changing    bool   // the card's visibility is still being changed
	revision    int    // counts the visibility reads, so each has its own revisions
}

// visibility fakes what the site says about the card's visibility and about earlier submissions.
func (s *ratingSite) visibility(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/me/cards/{roleId}/visibility", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.revision++
		state := "complete"
		if s.changing {
			state = "changing"
		}
		n := strconv.Itoa(s.revision)
		_ = json.NewEncoder(w).Encode(map[string]any{"workVisibility": map[string]any{
			"access": "unlisted", "syncState": state, "actions": []string{"submit_review"},
			"policyRevision": "policy-revision-" + n, "approvalRevision": "approval-revision-" + n,
		}})
	})
	mux.HandleFunc("GET /v1/me/cards/{roleId}/publication/operations/{id}", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		state := s.operation
		for _, sent := range s.submits {
			if state == "" && sent["operationId"] == r.PathValue("id") {
				state = "pending"
			}
		}
		if state == "" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"publication_operation_not_found"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"operation": map[string]string{"operationId": r.PathValue("id"), "state": state}})
	})
}

func (s *ratingSite) server(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/rating/questionnaire", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"version": 1, "locale": r.URL.Query().Get("locale"), "intro": "Answer for the card.", "pickRule": "Pick the closest option that is not milder.",
			"ratings": []map[string]string{{"id": "G", "name": "General"}, {"id": "PG15", "name": "15+"}},
			"topics": []map[string]any{
				{"id": "sex", "title": "Sexual content", "options": []map[string]string{{"id": "sex.kiss", "rating": "P", "text": "Kissing"}, {"id": "sex.explicit", "rating": "R", "text": "Explicit"}}},
				{"id": "violence", "title": "Violence", "options": []map[string]string{{"id": "violence.mild", "rating": "P", "text": "Mild"}, {"id": "violence.bloody", "rating": "PG15", "text": "Bloody"}}},
			},
			"other": map[string]any{"title": "Anything else?", "options": []map[string]string{{"id": "other.none", "rating": "G", "text": "No"}}},
		})
	})
	evaluate := func(body map[string]any) (map[string]any, bool) {
		if v, _ := body["version"].(float64); v != 1 {
			return nil, false
		}
		if o, _ := body["other"].(string); o == "" {
			return nil, false
		}
		topics, _ := body["topics"].(map[string]any)
		rating, desc := "G", []string{}
		for k, v := range topics {
			desc = append(desc, k)
			if v == "violence.bloody" {
				rating = "PG15"
			}
		}
		return map[string]any{"rating": rating, "descriptors": desc, "answers": body}, true
	}
	mux.HandleFunc("POST /v1/rating/evaluate", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		s.mu.Lock()
		s.evaluated++
		s.mu.Unlock()
		out, ok := evaluate(body)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"rating_version_outdated"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("PUT /v1/cards/{roleId}/rating-draft", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		s.mu.Lock()
		s.drafts = append(s.drafts, body)
		s.mu.Unlock()
		out, _ := evaluate(body)
		_ = json.NewEncoder(w).Encode(out)
	})
	s.visibility(mux)
	mux.HandleFunc("POST /v1/cards", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		s.mu.Lock()
		s.submits = append(s.submits, body)
		s.auths = append(s.auths, r.Header.Get("Authorization"))
		status := http.StatusCreated
		if n := len(s.submits) - 1; len(s.cardReplies) > 0 {
			status = s.cardReplies[min(n, len(s.cardReplies)-1)]
		}
		s.mu.Unlock()
		w.WriteHeader(status)
		if status >= 300 {
			_, _ = w.Write([]byte(`{"error":"upstream_error"}`))
			return
		}
		listing := "pending"
		if s.listed {
			listing = "approved"
		}
		reply := map[string]any{"id": body["roleId"], "status": listing, "versionId": "ver-1", "submissionId": "sub-1", "submissionStatus": cmp.Or(s.submission, "pending")}
		if s.notice != "" {
			reply["notice"] = map[string]string{"code": "submitted_as_ordinary_card", "message": s.notice}
		}
		_ = json.NewEncoder(w).Encode(reply)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func ratingFolder(t *testing.T, state card.State) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "card")
	f, err := card.Init(dir, "Mira", "en")
	if err != nil {
		t.Fatal(err)
	}
	f.Manifest.Tags = []string{"Roleplay"}
	f.Manifest.Media.Portrait = "https://images.example.test/cover.png"
	f.Definition = "A captain keeping watch at the port."
	f.Welcome = "Welcome aboard."
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	f.State = state
	if err := f.SaveState(); err != nil {
		t.Fatal(err)
	}
	return dir
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSubmitAndStatusCompareSavedCardImages(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	srv := (&ratingSite{}).server(t)
	dir := ratingFolder(t, card.State{Target: "owned", RoleID: "role-1", API: srv.URL})
	f, err := card.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	const cover = "assets/cover.png"
	const libraryURL = "https://cdn.test/library/cover.png"
	const cardURL = "https://cdn.test/card-media/role-1/cover.png"
	path := filepath.Join(dir, cover)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, "cover")
	sum, err := card.FileDigest(path)
	if err != nil {
		t.Fatal(err)
	}
	f.Manifest.Media.Portrait = cover
	f.Manifest.Media.BackgroundLandscape = cover
	f.Manifest.Media.Share = cover
	f.Definition = "A captain. See assets/cover.png"
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	// A single file can have separate URLs for inline text and the card itself.
	f.State.Assets = map[string]card.Asset{cover: {URL: libraryURL, SHA256: sum}}
	f.State.CardImagesRoleID = f.State.RoleID
	image := card.Asset{URL: cardURL, SHA256: sum}
	f.State.CardImages = map[string]card.Asset{
		"roleBackground": image, "roleBackgroundLandscape": image, "roleShareImage": image,
	}
	p, err := f.Build(map[string]string{cover: libraryURL})
	if err != nil {
		t.Fatal(err)
	}
	p.Card["roleBackground"], p.Card["roleAvatar"] = cardURL, cardURL
	p.Card["roleBackgroundLandscape"], p.Card["roleShareImage"] = cardURL, cardURL
	f.State.LocalHashes = p.Digests()
	if err := f.SaveState(); err != nil {
		t.Fatal(err)
	}
	if err := card.WriteRating(dir, &card.Rating{Answers: card.RatingAnswers{Version: 1, Other: "other.none"}, Rating: "G"}); err != nil {
		t.Fatal(err)
	}
	check := func(wantChanged bool) {
		t.Helper()
		out, stderr, err := runCLI(t, "card", "submit", dir, "--fandom", "Original", "--api", srv.URL, "--site", srv.URL, "--config-dir", cfg)
		if err != nil || strings.Contains(out+stderr, "Not pushed yet: card") != wantChanged {
			t.Errorf("submit changed=%v: %v, %s%s", wantChanged, err, out, stderr)
		}
		out, stderr, err = runCLI(t, "card", "status", dir, "--config-dir", cfg)
		if err != nil || strings.Contains(out+stderr, "Changed since last push: card") != wantChanged {
			t.Errorf("status changed=%v: %v, %s%s", wantChanged, err, out, stderr)
		}
	}
	check(false)
	writeFile(t, path, "other")
	check(true)
	writeFile(t, path, "cover")
	// An explicit local background still supplies both fields on push.
	f.Manifest.Media.Background = cover
	f.Manifest.Media.Portrait = "https://cdn.test/old.png"
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	check(false)
	f.Manifest.Name = "Renamed"
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	check(true)
}

func TestRateAnswersWritesRatingFile(t *testing.T) {
	cfg := authTestEnv(t)
	site := &ratingSite{}
	srv := site.server(t)
	dir := ratingFolder(t, card.State{})
	answers := filepath.Join(t.TempDir(), "answers.json")
	writeFile(t, answers, `{"version":1,"topics":{"violence":"violence.bloody"},"other":"other.none"}`)

	stdout, _, err := runCLI(t, "card", "rate", dir, "--answers", answers, "--json", "--api", srv.URL, "--site", srv.URL, "--config-dir", cfg)
	if err != nil {
		t.Fatal(err)
	}
	if site.evaluated != 1 {
		t.Fatalf("evaluate called %d times", site.evaluated)
	}
	var out struct {
		Rating      string             `json:"rating"`
		Descriptors []string           `json:"descriptors"`
		Answers     card.RatingAnswers `json:"answers"`
		File        string             `json:"file"`
	}
	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, stdout)
	}
	if out.Rating != "PG15" || out.File != filepath.Join(dir, card.RatingFile) || out.Answers.Topics["violence"] != "violence.bloody" {
		t.Fatalf("output = %+v", out)
	}
	r, err := card.ReadRating(dir)
	if err != nil {
		t.Fatal(err)
	}
	if r.Rating != "PG15" || r.Answers.Version != 1 || r.Answers.Other != "other.none" || len(r.Descriptors) != 1 {
		t.Fatalf("rating.json = %+v", r)
	}
	if len(site.drafts) != 0 {
		t.Fatalf("an unlinked folder saved a draft: %v", site.drafts)
	}
}

// A folder linked to an owned card also keeps the answers as the site's draft,
// so the website's submit form starts from them.
func TestRateSavesTheDraftForAnOwnedCard(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	site := &ratingSite{}
	srv := site.server(t)
	dir := ratingFolder(t, card.State{Target: "owned", RoleID: "role-1"})
	answers := filepath.Join(t.TempDir(), "answers.json")
	writeFile(t, answers, `{"version":1,"topics":{},"other":"other.none"}`)
	if _, _, err := runCLI(t, "card", "rate", dir, "--answers", answers, "--api", srv.URL, "--site", srv.URL, "--config-dir", cfg); err != nil {
		t.Fatal(err)
	}
	if len(site.drafts) != 1 || site.drafts[0]["other"] != "other.none" {
		t.Fatalf("drafts = %v", site.drafts)
	}
}

func TestRateRejectedAnswersWriteNothing(t *testing.T) {
	cfg := authTestEnv(t)
	srv := (&ratingSite{}).server(t)
	dir := ratingFolder(t, card.State{})
	answers := filepath.Join(t.TempDir(), "answers.json")
	writeFile(t, answers, `{"version":0,"topics":{},"other":"other.none"}`)
	_, _, err := runCLI(t, "card", "rate", dir, "--answers", answers, "--api", srv.URL, "--site", srv.URL, "--config-dir", cfg)
	if err == nil || !strings.Contains(err.Error(), "--questions") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, card.RatingFile)); !os.IsNotExist(err) {
		t.Fatalf("rating.json written for rejected answers: %v", err)
	}
}

func TestRateWithoutTerminalNeedsFlags(t *testing.T) {
	cfg := authTestEnv(t)
	srv := (&ratingSite{}).server(t)
	dir := ratingFolder(t, card.State{})
	_, _, err := runCLI(t, "card", "rate", dir, "--api", srv.URL, "--site", srv.URL, "--config-dir", cfg)
	if err == nil || !strings.Contains(err.Error(), "--questions --json") || !strings.Contains(err.Error(), "--answers") {
		t.Fatalf("err = %v", err)
	}
}

func TestRateQuestionsJSON(t *testing.T) {
	cfg := authTestEnv(t)
	srv := (&ratingSite{}).server(t)
	stdout, _, err := runCLI(t, "card", "rate", "--questions", "--locale", "ja", "--json", "--api", srv.URL, "--site", srv.URL, "--config-dir", cfg)
	if err != nil {
		t.Fatal(err)
	}
	var q map[string]any
	if err := json.Unmarshal([]byte(stdout), &q); err != nil || q["locale"] != "ja" || q["topics"] == nil {
		t.Fatalf("questions = %v (%v)", stdout, err)
	}
}

func TestRateInteractive(t *testing.T) {
	cfg := authTestEnv(t)
	site := &ratingSite{}
	srv := site.server(t)
	dir := ratingFolder(t, card.State{})
	app, out, _ := testApp()
	app.In = strings.NewReader("2\n2\n1\n")
	app.interactive = func() bool { return true }
	root := app.rootCommand()
	root.SetArgs([]string{"card", "rate", dir, "--api", srv.URL, "--site", srv.URL, "--config-dir", cfg})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	r, err := card.ReadRating(dir)
	if err != nil {
		t.Fatal(err)
	}
	if r.Rating != "PG15" || r.Answers.Topics["violence"] != "violence.bloody" || len(r.Answers.Topics) != 1 {
		t.Fatalf("rating.json = %+v", r)
	}
	if !strings.Contains(out.String(), "PG15") {
		t.Fatalf("output: %s", out.String())
	}
}

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func TestSubmitRetriesWithTheSameOperationID(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	site := &ratingSite{cardReplies: []int{http.StatusBadGateway, http.StatusCreated}}
	srv := site.server(t)
	dir := ratingFolder(t, card.State{Target: "owned", RoleID: "role-1"})
	if err := card.WriteRating(dir, &card.Rating{Answers: card.RatingAnswers{Version: 1, Topics: map[string]string{"sex": "sex.kiss"}, Other: "other.none"}, Rating: "P"}); err != nil {
		t.Fatal(err)
	}
	args := []string{"card", "submit", dir, "--fandom", "Original", "--api", srv.URL, "--site", srv.URL, "--config-dir", cfg}
	if _, _, err := runCLI(t, args...); err == nil {
		t.Fatal("first submit should fail")
	}
	f, _ := card.Load(dir)
	if f.State.Submission == nil || f.State.Submission.RoleID != "role-1" {
		t.Fatalf("operation not kept after a failure: %+v", f.State.Submission)
	}
	stdout, _, err := runCLI(t, append(args, "--json")...)
	if err != nil {
		t.Fatal(err)
	}
	if len(site.submits) != 2 {
		t.Fatalf("submits = %d", len(site.submits))
	}
	first, second := site.submits[0], site.submits[1]
	op, _ := first["operationId"].(string)
	if !uuidPattern.MatchString(op) || second["operationId"] != op {
		t.Fatalf("operation ids %v then %v", first["operationId"], second["operationId"])
	}
	for _, sent := range site.submits { // the retry repeats what was sent first
		if sent["expectedPolicyRevision"] != "policy-revision-1" || sent["expectedApprovalRevision"] != "approval-revision-1" {
			t.Fatalf("revisions = %v and %v", sent["expectedPolicyRevision"], sent["expectedApprovalRevision"])
		}
	}
	if first["roleId"] != "role-1" || first["fandom"] != "Original" || site.auths[0] != "Bearer tok" {
		t.Fatalf("body = %v, auth %q", first, site.auths[0])
	}
	answers, _ := first["ratingAnswers"].(map[string]any)
	topics, _ := answers["topics"].(map[string]any)
	if answers["version"] != float64(1) || answers["other"] != "other.none" || topics["sex"] != "sex.kiss" {
		t.Fatalf("ratingAnswers = %v", first["ratingAnswers"])
	}
	if !strings.Contains(stdout, `"versionId": "ver-1"`) {
		t.Fatalf("output: %s", stdout)
	}
	f, _ = card.Load(dir)
	if f.State.Submission != nil {
		t.Fatalf("operation kept after success: %+v", f.State.Submission)
	}
	// A later submission is a new operation.
	if _, _, err := runCLI(t, args...); err != nil {
		t.Fatal(err)
	}
	if site.submits[2]["operationId"] == op {
		t.Fatal("a new submission reused the confirmed operation id")
	}
}

func TestSubmitAfterAPushIsANewOperation(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	site := &ratingSite{cardReplies: []int{http.StatusBadGateway, http.StatusCreated}}
	srv := site.server(t)
	dir := ratingFolder(t, card.State{Target: "owned", RoleID: "role-1", Sections: map[string]string{card.SectionCard: "h1"}})
	if err := card.WriteRating(dir, &card.Rating{Answers: card.RatingAnswers{Version: 1, Other: "other.none"}, Rating: "G"}); err != nil {
		t.Fatal(err)
	}
	args := []string{"card", "submit", dir, "--api", srv.URL, "--site", srv.URL, "--config-dir", cfg}
	if _, _, err := runCLI(t, args...); err == nil {
		t.Fatal("first submit should fail")
	}
	// Only the card changed (say its introduction) and was pushed again: the
	// pending id belongs to the old card, and the site would answer it with
	// the version it made for that one.
	f, _ := card.Load(dir)
	f.State.Sections = map[string]string{card.SectionCard: "h2"}
	if err := f.SaveState(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runCLI(t, args...); err != nil {
		t.Fatal(err)
	}
	if len(site.submits) != 2 || site.submits[0]["operationId"] == site.submits[1]["operationId"] {
		t.Fatalf("a pushed change reused the pending operation id: %v", site.submits)
	}
}

func TestSubmitWithoutRatingFile(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	site := &ratingSite{}
	srv := site.server(t)
	dir := ratingFolder(t, card.State{Target: "owned", RoleID: "role-1"})
	_, _, err := runCLI(t, "card", "submit", dir, "--api", srv.URL, "--site", srv.URL, "--config-dir", cfg)
	if err == nil || !strings.Contains(err.Error(), "hearthroom card rate") {
		t.Fatalf("err = %v", err)
	}
	if len(site.submits) != 0 {
		t.Fatal("submitted without a rating")
	}
}

func TestSubmitTrialCard(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	site := &ratingSite{}
	srv := site.server(t)
	dir := ratingFolder(t, card.State{Target: "trial", RoleID: "trial-1"})
	_ = card.WriteRating(dir, &card.Rating{Answers: card.RatingAnswers{Version: 1, Other: "other.none"}})
	_, _, err := runCLI(t, "card", "submit", dir, "--api", srv.URL, "--site", srv.URL, "--config-dir", cfg)
	if err == nil || !strings.Contains(err.Error(), "card push --create") {
		t.Fatalf("err = %v", err)
	}
	if len(site.submits) != 0 {
		t.Fatal("submitted a trial card")
	}
}

// Resubmitting a listed card: the reply's status is the listing's ("approved"),
// but the new version is only waiting for review.
func TestSubmitListedCardWaitsForReview(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	site := &ratingSite{listed: true}
	srv := site.server(t)
	dir := ratingFolder(t, card.State{Target: "owned", RoleID: "role-1"})
	if err := card.WriteRating(dir, &card.Rating{Answers: card.RatingAnswers{Version: 1, Topics: map[string]string{"sex": "sex.kiss"}, Other: "other.none"}, Rating: "P"}); err != nil {
		t.Fatal(err)
	}
	args := []string{"card", "submit", dir, "--api", srv.URL, "--site", srv.URL, "--config-dir", cfg}
	stdout, _, err := runCLI(t, args...)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout, "waiting for review") || strings.Contains(stdout, ": approved") || !strings.Contains(stdout, "listed version stays up") {
		t.Fatalf("output: %s", stdout)
	}
	stdout, _, err = runCLI(t, append(args, "--json")...)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout, `"submissionId": "sub-1"`) || !strings.Contains(stdout, `"submissionStatus": "pending"`) || !strings.Contains(stdout, `"review": "pending"`) {
		t.Fatalf("json: %s", stdout)
	}
}

// A card marked as a game can be taken as an ordinary card. The site says so in
// the author's language, and the author has to see it.
func TestSubmitPrintsTheSiteNotice(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	site := &ratingSite{}
	srv := site.server(t)
	dir := ratingFolder(t, card.State{Target: "owned", RoleID: "role-1"})
	if err := card.WriteRating(dir, &card.Rating{Answers: card.RatingAnswers{Version: 1, Topics: map[string]string{"sex": "sex.kiss"}, Other: "other.none"}, Rating: "P"}); err != nil {
		t.Fatal(err)
	}
	args := []string{"card", "submit", dir, "--api", srv.URL, "--site", srv.URL, "--config-dir", cfg}
	plain, _, err := runCLI(t, args...)
	if err != nil {
		t.Fatal(err)
	}
	site.notice = "這次以一般卡片送審。"
	stdout, _, err := runCLI(t, args...)
	if err != nil {
		t.Fatal(err)
	}
	first, rest, _ := strings.Cut(plain, "\n")
	if want := first + "\n" + site.notice + "\n" + rest; stdout != want {
		t.Fatalf("got:\n%s\nwant:\n%s", stdout, want)
	}
	stdout, _, err = runCLI(t, append(args, "--json")...)
	if err != nil || !strings.Contains(stdout, `"code": "submitted_as_ordinary_card"`) {
		t.Fatalf("json: %s, %v", stdout, err)
	}
}

func TestSubmitReplayShowsCurrentSubmissionStatus(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	srv := httptest.NewServer(withCardVisibility(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"card-1","versionId":"ver-1","status":"approved","submissionId":"sub-1","submissionStatus":"approved"}`))
	}))
	defer srv.Close()
	dir := ratingFolder(t, card.State{Target: "owned", RoleID: "role-1"})
	if err := card.WriteRating(dir, &card.Rating{Answers: card.RatingAnswers{Version: 1, Other: "other.none"}, Rating: "G"}); err != nil {
		t.Fatal(err)
	}
	args := []string{"card", "submit", dir, "--api", srv.URL, "--site", srv.URL, "--config-dir", cfg}
	out, _, err := runCLI(t, append(args, "--json")...)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	_ = json.Unmarshal([]byte(out), &result)
	if result["review"] != "approved" || result["submissionId"] != "sub-1" {
		t.Fatalf("replay result: %s", out)
	}
	out, _, err = runCLI(t, args...)
	if err != nil || strings.Contains(out, "waiting for review") || !strings.Contains(out, "approved") {
		t.Fatalf("replay human output %s %v", out, err)
	}
}
