package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/auth"
)

// reviewRatingServer answers the card read and the rating change like the site.
func reviewRatingServer(t *testing.T, readStatus, writeStatus int, writeReply string) (*httptest.Server, *[]reviewAIRequest) {
	t.Helper()
	var got []reviewAIRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("must use the signed-in account on %s %s", r.Method, r.URL)
		}
		req := reviewAIRequest{method: r.Method, path: r.URL.EscapedPath()}
		if raw, _ := io.ReadAll(r.Body); len(raw) > 0 {
			_ = json.Unmarshal(raw, &req.body)
		}
		got = append(got, req)
		if r.Method == http.MethodGet {
			w.WriteHeader(readStatus)
			if readStatus != 200 {
				_, _ = io.WriteString(w, `{"error":"not a reviewer"}`)
				return
			}
			_, _ = io.WriteString(w, `{"card":{"name":"Synthetic roulette","rating":"R","ratingFloor":null,"status":"approved","canCorrectRating":true},"events":[{"actor":"someone"}]}`)
			return
		}
		w.WriteHeader(writeStatus)
		_, _ = io.WriteString(w, writeReply)
	}))
	t.Cleanup(srv.Close)
	return srv, &got
}

func TestReviewRatingShowsTheChangeBeforeSending(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	t.Setenv(EnvReviewKey, "shadow-key")
	srv, got := reviewRatingServer(t, 200, 200, `{}`)
	out, _, err := runCLI(t, reviewAIArgs(srv, cfg, "review", "rating", "105309", "--set", "pg12", "--reason", "Rated too high")...)
	if err != nil {
		t.Fatal(err)
	}
	if len(*got) != 1 || (*got)[0].method != http.MethodGet || (*got)[0].path != "/v1/moderation/cards/105309" {
		t.Fatalf("a preview must only read: %+v", *got)
	}
	var plan map[string]any
	if err := json.Unmarshal([]byte(out), &plan); err != nil {
		t.Fatalf("%q: %v", out, err)
	}
	if plan["changed"] != false || plan["name"] != "Synthetic roulette" || plan["from"] != "R" || plan["to"] != "PG12" || !strings.Contains(plan["next"].(string), "--yes") {
		t.Fatalf("preview %v", plan)
	}
	if strings.Contains(out, "someone") {
		t.Fatal("the preview must not print the card's moderation history")
	}
}

// The site answers with another earlier rating than the read, as it does for a
// retried operation; the site's answer is what counts.
func TestReviewRatingSendsOnceConfirmed(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	const operationID = "00112233-4455-4677-8899-aabbccddeeff"
	srv, got := reviewRatingServer(t, 200, 200, `{"cardId":"105309","before":{"rating":"PG15","floor":null},"rating":"PG12","floor":"PG12","lockOnly":false}`)
	out, _, err := runCLI(t, reviewAIArgs(srv, cfg, "review", "rating", "105309", "--set", "PG12", "--reason", " Rated too high ", "--operation-id", operationID, "--yes")...)
	if err != nil {
		t.Fatal(err)
	}
	if len(*got) != 2 {
		t.Fatalf("requests %+v", *got)
	}
	req := (*got)[1]
	if req.method != http.MethodPost || req.path != "/v1/moderation/cards/105309/rating" || len(req.body) != 3 ||
		req.body["rating"] != "PG12" || req.body["reason"] != "Rated too high" || req.body["operationId"] != operationID {
		t.Fatalf("request %+v", req)
	}
	var done map[string]any
	if err := json.Unmarshal([]byte(out), &done); err != nil {
		t.Fatal(err)
	}
	if done["changed"] != true || done["name"] != "Synthetic roulette" || done["operationId"] != operationID || done["from"] != "PG15" || done["to"] != "PG12" || done["floor"] != "PG12" {
		t.Fatalf("output %v", done)
	}
}

// The server decides who may do this. A refusal must fail the command.
func TestReviewRatingReportsTheServersRefusal(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	args := []string{"review", "rating", "105309", "--set", "PG12", "--reason", "Rated too high", "--yes"}

	srv, got := reviewRatingServer(t, 403, 200, `{}`)
	if _, _, err := runCLI(t, reviewAIArgs(srv, cfg, args...)...); err == nil || !strings.Contains(err.Error(), "not a reviewer") {
		t.Fatalf("not a reviewer: %v", err)
	}
	if len(*got) != 1 {
		t.Fatalf("nothing may be sent after the refusal: %+v", *got)
	}
	srv, _ = reviewRatingServer(t, 200, 403, `{"error":"moderation_self_review"}`)
	if out, _, err := runCLI(t, reviewAIArgs(srv, cfg, args...)...); err == nil || !strings.Contains(err.Error(), "moderation_self_review") || strings.Contains(out, "changed") {
		t.Fatalf("own card: %q %v", out, err)
	}
}

func TestReviewRatingChecksItsInputFirst(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "tok")
	srv, got := reviewRatingServer(t, 200, 200, `{}`)
	for name, args := range map[string][]string{
		"not a card number": {"../105309", "--set", "PG12", "--reason", "x"},
		"unknown rating":    {"105309", "--set", "R18", "--reason", "x"},
		"blank reason":      {"105309", "--set", "PG12", "--reason", "  "},
		"no reason":         {"105309", "--set", "PG12"},
		"long reason":       {"105309", "--set", "PG12", "--reason", strings.Repeat("長", 501)},
		"bad operation":     {"105309", "--set", "PG12", "--reason", "x", "--operation-id", "1"},
	} {
		if _, _, err := runCLI(t, reviewAIArgs(srv, cfg, append([]string{"review", "rating"}, args...)...)...); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if len(*got) != 0 {
		t.Fatalf("invalid input reached the server: %+v", *got)
	}
}
