package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/preview"
)

func TestGamePreviewCLIJSONOutputAndErrorExitCode(t *testing.T) {
	if _, err := preview.FindChrome(); err != nil {
		t.Skip("no local Chrome found:", err)
	}
	cfg := authTestEnv(t)

	// 1. Clean game card: exits 0, produces phone.png + desktop.png + report.json.
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "card.json"), `{"formatVersion":1,"name":"CLI Preview Fixture","language":"zh-Hant","game":{"engine":"dom","tags":[19]}}`)
	writeFile(t, filepath.Join(dir, "rules.json"), `{"pageMode":"sandbox","rules":[{"id":"game-launch","name":"Launch","find":"⟦hearthroom-game-launch⟧","enabled":true,"replace":"<script type=\"module\">window.sdk.stage.open('full');const d=document.createElement('div');d.textContent='OK';window.sdk.stage.el().append(d);</script>"}]}`)

	out, _, err := runCLI(t, "--config-dir", cfg, "game", "preview", dir, "--wait", "100ms", "--json")
	if err != nil {
		t.Fatalf("clean game preview failed: %v\n%s", err, out)
	}
	var report preview.GamePreviewReport
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, out)
	}
	if report.Status != "ok" || report.ErrorCount != 0 || len(report.Shots) != 2 {
		t.Fatalf("unexpected report: %+v", report)
	}
	if report.Shots[0].Size.W != 390 || report.Shots[0].Size.H != 844 || report.Shots[1].Size.W != 1440 || report.Shots[1].Size.H != 900 {
		t.Fatalf("unexpected default sizes: %+v", report.Shots)
	}
	for _, s := range report.Shots {
		if _, statErr := os.Stat(filepath.Join(report.OutDir, s.Shot)); statErr != nil {
			t.Fatalf("missing shot %s: %v", s.Shot, statErr)
		}
	}
	if _, statErr := os.Stat(filepath.Join(report.OutDir, "report.json")); statErr != nil {
		t.Fatalf("missing report.json: %v", statErr)
	}

	// 2. Card with console.error: exits non-zero and includes error in JSON report.
	badDir := t.TempDir()
	writeFile(t, filepath.Join(badDir, "card.json"), `{"formatVersion":1,"name":"Broken Preview Fixture","language":"en","game":{"engine":"dom","tags":[19]}}`)
	writeFile(t, filepath.Join(badDir, "rules.json"), `{"pageMode":"sandbox","rules":[{"id":"game-launch","name":"Launch","find":"⟦hearthroom-game-launch⟧","enabled":true,"replace":"<script type=\"module\">window.sdk.stage.open('full');console.error('preview-cli-error');</script>"}]}`)

	badOut, _, badErr := runCLI(t, "--config-dir", cfg, "game", "preview", badDir, "--sizes", "390x844", "--wait", "100ms", "--json")
	if badErr == nil {
		t.Fatalf("expected non-zero exit for card with console.error; stdout=%s", badOut)
	}
	if !strings.Contains(badOut, "preview-cli-error") {
		t.Fatalf("expected console error in JSON output, got:\n%s", badOut)
	}
}

func TestGamePreviewPlayersFlagValidation(t *testing.T) {
	cfg := authTestEnv(t)
	dir := t.TempDir()
	_, stderr, err := runCLI(t, "--config-dir", cfg, "game", "preview", dir, "--players", "4", "--check")
	if err == nil || !strings.Contains(stderr+err.Error(), "--players cannot be combined with --check") {
		t.Fatalf("expected error combining --players and --check, got err=%v stderr=%q", err, stderr)
	}
	_, stderr, err = runCLI(t, "--config-dir", cfg, "game", "preview", dir, "--players", "1")
	if err == nil || !strings.Contains(stderr+err.Error(), "--players must be 0") {
		t.Fatalf("expected error for --players 1, got err=%v stderr=%q", err, stderr)
	}
}
