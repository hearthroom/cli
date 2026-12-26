package cli

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/card"
)

// withCardVisibility answers what `card submit` reads first and passes the rest to next.
func withCardVisibility(next http.HandlerFunc) http.HandlerFunc {
	mux := http.NewServeMux()
	(&ratingSite{}).visibility(mux)
	mux.HandleFunc("/", next)
	return mux.ServeHTTP
}

// The site gives an approved card its public access only when the submission named the visibility
// it was made for.
func TestSubmitSendsTheVisibilityItWasMadeFor(t *testing.T) {
	site := &ratingSite{}
	args, _ := updateSubmitArgs(t, site)
	if _, _, err := runCLI(t, args...); err != nil {
		t.Fatal(err)
	}
	if len(site.submits) != 1 || site.submits[0]["expectedPolicyRevision"] != "policy-revision-1" || site.submits[0]["expectedApprovalRevision"] != "approval-revision-1" {
		t.Fatalf("submitted %+v", site.submits)
	}
}

func TestSubmitWaitsForAVisibilityChange(t *testing.T) {
	site := &ratingSite{changing: true}
	args, dir := updateSubmitArgs(t, site)
	_, _, err := runCLI(t, args...)
	if err == nil || !strings.Contains(err.Error(), "still changing") {
		t.Fatalf("err = %v", err)
	}
	f, lerr := card.Load(dir)
	if lerr != nil {
		t.Fatal(lerr)
	}
	if len(site.submits) != 0 || f.State.Submission != nil {
		t.Fatalf("submitted %+v, pending %+v", site.submits, f.State.Submission)
	}
}

// A submission the site never took, or gave up on, starts again with the current visibility.
func TestSubmitStartsAgainWhenTheSiteHasNoOpenSubmission(t *testing.T) {
	for name, state := range map[string]string{"never arrived": "", "given up": "conflict"} {
		t.Run(name, func(t *testing.T) {
			site := &ratingSite{cardReplies: []int{http.StatusBadGateway, http.StatusCreated}}
			args, dir := updateSubmitArgs(t, site)
			if _, _, err := runCLI(t, args...); err == nil {
				t.Fatal("first submit should fail")
			}
			first := site.submits[0]["operationId"]
			site.operation = state
			if state == "" { // forget it, as if the request had been lost on the way
				site.submits, site.cardReplies = nil, nil
			}
			if _, _, err := runCLI(t, args...); err != nil {
				t.Fatal(err)
			}
			last := site.submits[len(site.submits)-1]
			if last["operationId"] == first || last["expectedPolicyRevision"] != "policy-revision-2" {
				t.Fatalf("second submission %+v, first id %v", last, first)
			}
			f, err := card.Load(dir)
			if err != nil || f.State.Submission != nil {
				t.Fatalf("pending %+v (%v)", f.State.Submission, err)
			}
		})
	}
}

// A submission an older CLI left behind has no visibility, and the site already has it. Repeating it
// cannot add one, so the author is told to submit once more, and that submission has it.
func TestSubmitFinishingAnOlderSubmissionAsksForAnother(t *testing.T) {
	for _, tc := range []struct {
		status, want string
		json         bool
	}{
		{"pending", "card withdraw", false},
		{"approved", "again to add one", false},
		{"approved", "again to add one", true},
	} {
		t.Run(tc.status+map[bool]string{true: " json"}[tc.json], func(t *testing.T) {
			site := &ratingSite{operation: "complete", submission: tc.status}
			args, dir := updateSubmitArgs(t, site)
			leaveOlderSubmission(t, dir)
			run := args
			if tc.json {
				run = append(append([]string{}, args...), "--json")
			}
			stdout, stderr, err := runCLI(t, run...)
			if err != nil {
				t.Fatal(err)
			}
			said := stderr
			if tc.json {
				var reply struct {
					Next string `json:"next"`
				}
				if err := json.Unmarshal([]byte(stdout), &reply); err != nil {
					t.Fatal(err)
				}
				said = reply.Next
			}
			if !strings.Contains(said, "older CLI") || !strings.Contains(said, tc.want) {
				t.Fatalf("said %q", said)
			}
			if _, sent := site.submits[0]["expectedPolicyRevision"]; sent {
				t.Fatalf("the repeated submission changed: %+v", site.submits[0])
			}
			site.operation = ""
			_, stderr, err = runCLI(t, args...)
			if err != nil || strings.Contains(stderr, "older CLI") {
				t.Fatalf("second submit: %q %v", stderr, err)
			}
			if site.submits[1]["expectedPolicyRevision"] == nil || site.submits[1]["operationId"] == site.submits[0]["operationId"] {
				t.Fatalf("submitted %+v", site.submits)
			}
		})
	}
}

func leaveOlderSubmission(t *testing.T, dir string) string {
	t.Helper()
	f, err := card.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	rating, err := card.ReadRating(dir)
	if err != nil {
		t.Fatal(err)
	}
	op := "11111111-2222-4333-8444-555555555555"
	digest := card.Digest(map[string]any{"roleId": f.State.RoleID, "answers": rating.Answers, "fandom": "", "sections": f.State.Sections})
	f.State.Submission = &card.Submission{RoleID: f.State.RoleID, OperationID: op, Digest: digest}
	if err := f.SaveState(); err != nil {
		t.Fatal(err)
	}
	return op
}
