package cli

import (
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

// A submission an older CLI left behind has no visibility, and the site already has it. It is repeated
// unchanged. The card needs nothing more after approval, so the author is not told to submit again.
func TestSubmitFinishesAnOlderSubmissionWithoutAskingForAnother(t *testing.T) {
	for _, status := range []string{"pending", "approved"} {
		for _, format := range []string{"text", "json"} {
			t.Run(status+" "+format, func(t *testing.T) {
				site := &ratingSite{operation: "complete", submission: status}
				args, dir := updateSubmitArgs(t, site)
				op := leaveOlderSubmission(t, dir)
				if format == "json" {
					args = append(args, "--json")
				}
				stdout, stderr, err := runCLI(t, args...)
				if err != nil {
					t.Fatal(err)
				}
				if said := stdout + stderr; strings.Contains(said, "older CLI") || strings.Contains(said, "card submit") || strings.Contains(said, `"next"`) {
					t.Fatalf("said %q", said)
				}
				if _, sent := site.submits[0]["expectedPolicyRevision"]; sent || site.submits[0]["operationId"] != op {
					t.Fatalf("the repeated submission changed: %+v", site.submits[0])
				}
			})
		}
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
