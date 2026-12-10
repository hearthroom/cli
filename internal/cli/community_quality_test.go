package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCommunityCardQualitySignal(t *testing.T) {
	cfg := authTestEnv(t)
	const length = `{"id":"100001","name":"Card","qualitySignal":{"lengthCharacters":0,"deepPlay":null}}`
	const deep = `{"id":"100002","name":"Second","qualitySignal":{"lengthCharacters":12000,"deepPlay":{"rate":82}}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/cards":
			_, _ = w.Write([]byte(`{"items":[` + length + `,` + deep + `,{"id":"100003","name":"Older"}]}`))
		case "/v1/cards/100002":
			_, _ = w.Write([]byte(deep))
		case "/v1/cards/100002/quality":
			_, _ = w.Write([]byte(`{"length":{"total":23000,"setting":3000,"worldbook":{"entries":18,"characters":19000},"openings":{"count":3,"characters":1000},"presentation":{"openingPage":true,"displayRules":2,"panel":false}},"deepPlay":{"rate":82,"medianTurns":6.5},"rating":null,"comments":4}`))
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	run := func(args ...string) string {
		t.Helper()
		stdout, _, err := runCLI(t, append(args, "--site", srv.URL, "--config-dir", cfg)...)
		if err != nil {
			t.Fatal(err)
		}
		return stdout
	}

	board := run("search")
	for _, want := range []string{"82% retention rate", "Older"} {
		if !strings.Contains(board, want) {
			t.Errorf("board missing %q: %s", want, board)
		}
	}
	// The board no longer prints a length total.
	if strings.Contains(board, "chars") {
		t.Errorf("board shows card length: %s", board)
	}
	got := run("card", "view", "100002")
	for _, want := range []string{"82% retention rate", "3,000 chars", "18 entries / 19,000 chars", "2 rules"} {
		if !strings.Contains(got, want) {
			t.Errorf("details missing %q: %s", want, got)
		}
	}
	// No opening count and no length total on the card view either.
	for _, unwanted := range []string{"23,000", "1,000 chars"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("details show %q: %s", unwanted, got)
		}
	}
	var decoded map[string]any
	if raw := run("card", "view", "100002", "--json"); json.Unmarshal([]byte(raw), &decoded) != nil || decoded["qualitySignal"] == nil {
		t.Fatalf("JSON lost server projection: %s", raw)
	}
	signal := decoded["qualitySignal"].(map[string]any)
	deepPlay := signal["deepPlay"].(map[string]any)
	if len(deepPlay) != 1 || deepPlay["rate"] != float64(82) {
		t.Fatalf("unexpected public retention projection: %#v", deepPlay)
	}
}
