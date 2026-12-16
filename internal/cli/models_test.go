package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/auth"
	"github.com/hearthroom/cli/internal/output"
)

func TestModelsCommandTextAndJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/open/v1/models" || r.URL.Query().Get("view") != "author" {
			t.Errorf("unexpected request: %s?%s", r.URL.Path, r.URL.RawQuery)
			w.WriteHeader(404)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"groups": []map[string]any{
				{
					"group": "DeepSeek",
					"models": []map[string]any{
						{"modelId": "deepseek-v4-flash", "name": "DeepSeek V4 Flash", "supportsTools": true},
					},
				},
				{
					"group": "Seed",
					"models": []map[string]any{
						{"modelId": "seed-no-tools", "name": "Seed NoTools", "supportsTools": false},
					},
				},
			},
		})
	}))
	defer srv.Close()

	t.Setenv(auth.EnvToken, "test-token")
	cfgDir := t.TempDir()

	// Text output
	var outBuf, errBuf bytes.Buffer
	app := &App{Out: output.Printer{Out: &outBuf, Err: &errBuf}}
	root := app.rootCommand()
	root.SetArgs([]string{"--api", srv.URL, "--config-dir", cfgDir, "models", "--author"})
	if err := root.ExecuteContext(context.Background()); err != nil {
		t.Fatalf("models --author text failed: %v", err)
	}
	got := outBuf.String()
	if !strings.Contains(got, "DeepSeek") || !strings.Contains(got, "deepseek-v4-flash") || !strings.Contains(got, "tools") || !strings.Contains(got, "text-only") {
		t.Fatalf("unexpected models --author output:\n%s", got)
	}

	// JSON output
	outBuf.Reset()
	errBuf.Reset()
	appJSON := &App{Out: output.Printer{Out: &outBuf, Err: &errBuf}}
	rootJSON := appJSON.rootCommand()
	rootJSON.SetArgs([]string{"--json", "--api", srv.URL, "--config-dir", cfgDir, "models", "--author"})
	if err := rootJSON.ExecuteContext(context.Background()); err != nil {
		t.Fatalf("models json failed: %v", err)
	}
	var parsed authorModelsResponse
	if err := json.Unmarshal(outBuf.Bytes(), &parsed); err != nil || len(parsed.Groups) != 2 {
		t.Fatalf("unexpected json output: err=%v raw=%s", err, outBuf.String())
	}
}
