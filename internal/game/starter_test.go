package game_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/component"
	"github.com/hearthroom/cli/internal/game"
)

func TestReplayRecognizesCommunityGameCore(t *testing.T) {
	dir := t.TempDir()
	coreRel := "assets/components/community/game-core@1.0.9"
	coreCode := `
export function createGame() {
  const state = { ok: true };
  return {
    state,
    dispatch() { return { ok: true }; },
    log() { return []; },
    replay() { return state; },
  };
}
export async function hashState() { return "deadbeef"; }
`
	coreDir := filepath.Join(dir, filepath.FromSlash(coreRel), "dist")
	if err := os.MkdirAll(coreDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(coreDir, "index.mjs"), []byte(coreCode), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "assets", "game"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "game", "definition.mjs"), []byte("export default {};\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(coreCode))
	lock := component.Lock{
		Version: 1,
		Hosting: component.Hosting{Assets: "library"},
		Components: []component.Locked{{
			ID:             "community/game-core",
			Version:        "1.0.9",
			Source:         "github:hearthroom/components-community",
			Commit:         strings.Repeat("a", 40),
			ManifestSHA256: strings.Repeat("b", 64),
			Dir:            coreRel,
			Files: []component.LockFileEntry{{
				Path:   "dist/index.mjs",
				SHA256: hex.EncodeToString(sum[:]),
			}},
		}},
	}
	if err := component.SaveLock(dir, lock); err != nil {
		t.Fatal(err)
	}

	res, err := game.Replay(context.Background(), dir, "", "")
	if err != nil {
		t.Fatalf("expected community/game-core replay to succeed, got: %v", err)
	}
	if res.Hash != "deadbeef" {
		t.Fatalf("expected hash deadbeef, got %+v", res)
	}

	// Missing both official/game-core and community/game-core returns clear error mentioning both.
	emptyDir := t.TempDir()
	if err := component.SaveLock(emptyDir, component.EmptyLock()); err != nil {
		t.Fatal(err)
	}
	if _, err := game.Replay(context.Background(), emptyDir, "", ""); err == nil ||
		!strings.Contains(err.Error(), "official/game-core") || !strings.Contains(err.Error(), "community/game-core") {
		t.Fatalf("expected missing game-core error mentioning both sources, got: %v", err)
	}
}
