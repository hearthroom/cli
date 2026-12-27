package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/auth"
	"github.com/hearthroom/cli/internal/card"
)

func TestPushContextCreditEstimates(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "fixture")
	f, err := card.Init(t.TempDir(), "Synthetic", "en")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(f.Dir, "contexts")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "guide.json"), `{"id":"guide","name":"Guide","preset":"contexts/guide.preset.json"}`)
	writeFile(t, filepath.Join(dir, "guide.preset.json"), `{"schemaVersion":"hearthroom.st-preset.v1","st":{"prompts":[],"prompt_order":[]},"selection":{"profileId":0}}`)
	for _, tc := range []struct{ name, field, value, want string }{
		{"typical", `"expectedCharge":8,`, "8", "about 8 credits"},
		{"one", `"expectedCharge":1,`, "1", "about 1 credit per call"},
		{"zero", `"expectedCharge":0,`, "0", "about 0 credits"},
		{"unknown", `"expectedCharge":null,`, "null", "estimate unavailable"},
		{"legacy", "", "null", "estimate unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.Path != "/open/v1/role/context-preflight" {
					t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
					w.WriteHeader(404)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				io.WriteString(w, `{"contexts":[{"id":"guide","fixedPrefixTokens":44,"materials":["preset"]}],"contextQuotes":[{"id":"guide","model":{"id":"test","name":"Fixture"},`+tc.field+`"maxCharge":117,"requestMaxCharge":97,"compactionMaxCharge":20}]}`)
			}))
			defer srv.Close()
			args := []string{"card", "push", f.Dir, "--create", "--dry-run", "--force", "--skip-media", "--api", srv.URL, "--config-dir", cfg}
			out, diag, err := runCLI(t, args...)
			if err != nil {
				t.Fatalf("preview failed: %v %s", err, diag)
			}
			if !strings.Contains(out, "guide (Fixture)") || !strings.Contains(out, tc.want) ||
				strings.Contains(out, "117") || strings.Contains(out, "admission") ||
				strings.Contains(out, "higher or lower") != (tc.value != "null") {
				t.Errorf("unexpected context estimate:\n%s", out)
			}
			raw, _, err := runCLI(t, append(args, "--json")...)
			if err != nil {
				t.Fatal(err)
			}
			var result struct {
				Push struct{ ContextQuotes []map[string]json.RawMessage }
			}
			if err := json.Unmarshal([]byte(raw), &result); err != nil || len(result.Push.ContextQuotes) != 1 {
				t.Fatalf("invalid JSON result: %v %s", err, raw)
			}
			quote := result.Push.ContextQuotes[0]
			for key, want := range map[string]string{"expectedCharge": tc.value, "maxCharge": "117", "requestMaxCharge": "97", "compactionMaxCharge": "20"} {
				if string(quote[key]) != want {
					t.Errorf("%s = %s, want %s", key, quote[key], want)
				}
			}
		})
	}
}

func TestModelsCreditEstimates(t *testing.T) {
	cfg := authTestEnv(t)
	t.Setenv(auth.EnvToken, "fixture")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `[{"group":"demo","families":[{"variants":[
            {"value":"flat","billingType":"fixed","costScore":12},
            {"value":"usage","billingType":"dynamic","estSource":"model","estMinScore":8,"estMaxScore":117},
            {"value":"formula","billingType":"dynamic","estSource":"formula","estMinScore":1,"estMaxScore":999},
            {"value":"history","billingType":"dynamic","estSource":"conversation","estMinScore":0,"estMaxScore":117},
            {"value":"legacy","estMinScore":2,"estMaxScore":117},
            {"value":"missing","billingType":"dynamic","estSource":"model","estMinScore":null,"estMaxScore":117}
        ]}]}]`)
	}))
	defer srv.Close()
	args := []string{"models", "--api", srv.URL, "--config-dir", cfg}
	out, _, err := runCLI(t, args...)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "~8") || !strings.Contains(out, "~0") || !strings.Contains(out, "12") ||
		strings.Count(out, "unavailable") != 3 || strings.Contains(out, "117") ||
		strings.Contains(out, "999") || !strings.Contains(out, "higher or lower") {
		t.Errorf("unexpected catalog:\n%s", out)
	}
	raw, _, err := runCLI(t, append(args, "--json")...)
	if err != nil || !strings.Contains(raw, `"estMaxScore": 117`) || !strings.Contains(raw, `"estMinScore": 8`) {
		t.Errorf("catalog JSON: %s %v", raw, err)
	}
}
