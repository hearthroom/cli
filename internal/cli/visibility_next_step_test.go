package cli

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/api"
)

func visibilityBody(fields string) string {
	return `{"workVisibility":{"syncState":"complete","policyRevision":"p1","approvalRevision":"a1",` + fields + `}}`
}

func TestVisibilitySetPublicOnAPublicCardSaysSo(t *testing.T) {
	for _, tc := range []struct{ name, fields, hint string }{
		{"approved before access records", `"access":"public","effectiveAccess":"public","revisionState":"unknown","actions":["set_private","set_unlisted","submit_update"]`, ""},
		{"unchanged", `"access":"public","effectiveAccess":"public","revisionState":"same","actions":["set_private","set_unlisted","restore_public"]`, ""},
		{"edited after approval", `"access":"public","effectiveAccess":"public","revisionState":"changed","actions":["set_private","set_unlisted","submit_update"]`, "hearthroom card submit"},
		{"update waiting for review", `"access":"public","effectiveAccess":"public","update":"pending","revisionState":"changed","actions":["set_private","set_unlisted","cancel_review"]`, "update is waiting for review"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fail := func(http.ResponseWriter, *http.Request) { t.Error("a public card was sent another change") }
			srv, dir, cfg := visibilityFixture(t, fail, fail, visibilityBody(tc.fields))
			out, err := visibilityRun(t, srv, dir, cfg, "set", "public")
			if err != nil || !strings.Contains(out, `"access": "public"`) || (tc.hint != "") != strings.Contains(out, `"hint"`) || !strings.Contains(out, tc.hint) {
				t.Fatalf("%s %v", out, err)
			}
			text, _, err := runCLI(t, "card", "visibility", "set", "public", dir, "--api", srv.URL, "--site", srv.URL, "--config-dir", cfg)
			if strings.Contains(tc.hint, "waiting") && strings.Contains(out+text, "card submit") {
				t.Fatalf("a waiting update was sent to review again: %s %s", out, text)
			}
			if err != nil || !strings.Contains(text, "already public") || !strings.Contains(text, tc.hint) {
				t.Fatalf("%s %v", text, err)
			}
			state, err := os.ReadFile(filepath.Join(dir, ".hearthroom", "state.json"))
			if err != nil || strings.Contains(string(state), "visibilityOperation") {
				t.Fatalf("an operation was recorded: %s %v", state, err)
			}
		})
	}
}

// Access can stay "public" while the site withholds the card; that is not "already public".
func TestVisibilitySetPublicOnAWithheldCardAsksTheSite(t *testing.T) {
	posts := 0
	srv, dir, cfg := visibilityFixture(t, func(w http.ResponseWriter, r *http.Request) {
		posts++
		w.WriteHeader(409)
		_, _ = w.Write([]byte(`{"error":"visibility_restricted"}`))
	}, func(http.ResponseWriter, *http.Request) { t.Error("unexpected operation read") },
		visibilityBody(`"access":"public","effectiveAccess":"denied","restriction":"suspended","actions":["set_private"]`))
	out, err := visibilityRun(t, srv, dir, cfg, "set", "public")
	if err == nil || posts != 1 || strings.Contains(out, "already public") {
		t.Fatalf("posts=%d %s %v", posts, out, err)
	}
}

func TestVisibilityReviewRequiredNamesTheNextStep(t *testing.T) {
	for _, tc := range []struct {
		name, fields, want string
		submit             bool
	}{
		{"edited after approval", `"access":"private","effectiveAccess":"owner","everPublic":true,"review":"none","restoreReason":"content_changed","actions":["submit_review"]`, "changed after it was approved", true},
		{"never approved", `"access":"unlisted","effectiveAccess":"link","everPublic":false,"review":"none","restoreReason":"no_approval","actions":["submit_review"]`, "has not passed review", true},
		{"waiting", `"access":"unlisted","effectiveAccess":"link","everPublic":false,"review":"pending","restoreReason":"no_approval","actions":["cancel_review"]`, "waiting for review", false},
		{"site asked for a review", `"access":"private","effectiveAccess":"owner","everPublic":true,"requiresReview":true,"review":"none","restoreReason":"revision_unknown","actions":["submit_review"]`, "needs a new review", true},
		{"approval unavailable", `"access":"private","effectiveAccess":"owner","everPublic":true,"review":"revoked","restoreReason":"revision_unknown","actions":["submit_review"]`, "needs a new review", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, dir, cfg := visibilityFixture(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(409)
				_, _ = w.Write([]byte(`{"error":"review_required"}`))
			}, func(http.ResponseWriter, *http.Request) { t.Error("definitive rejection read as unknown") }, visibilityBody(tc.fields))
			_, err := visibilityRun(t, srv, dir, cfg, "set", "public")
			if err == nil || !strings.Contains(err.Error(), "review_required") || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("%v", err)
			}
			if strings.Contains(err.Error(), "hearthroom card submit "+dir) != tc.submit {
				t.Fatalf("submit advice: %v", err)
			}
		})
	}
}

// An event card's access is held by the event. Submitting it again does not open it, and updates
// may be paused, so the message must not send the author there.
func TestVisibilityOfAnEventCardIsNotSentToReview(t *testing.T) {
	for target, want := range map[string]string{"public": "try again later", "unlisted": "cannot be shared by link"} {
		t.Run(target, func(t *testing.T) {
			srv, dir, cfg := visibilityFixture(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(409)
				_, _ = w.Write([]byte(`{"error":"event_entry_locked"}`))
			}, func(http.ResponseWriter, *http.Request) { t.Error("definitive rejection read as unknown") })
			_, err := visibilityRun(t, srv, dir, cfg, "set", target)
			if err == nil || !strings.Contains(err.Error(), "event_entry_locked") || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "card submit") {
				t.Fatalf("%v", err)
			}
		})
	}
}

func TestSubmitDuringAnEventPauseNamesTheNextStep(t *testing.T) {
	err := submitError(&api.Error{Status: 409, Code: "event_content_locked"}, "card")
	if !strings.Contains(err.Error(), "event_content_locked") || !strings.Contains(err.Error(), "until updates resume") {
		t.Fatalf("%v", err)
	}
}
