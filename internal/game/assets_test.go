package game

import (
	"os"
	"path/filepath"
	"testing"
)

func TestManifestIncludesGodotPCK(t *testing.T) {
	dir := t.TempDir()
	godotDir := filepath.Join(dir, "assets", "godot")
	if err := os.MkdirAll(godotDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pck := []byte("GDPC\x02\x00\x00\x00\x04\x00\x00\x00\x08\x00\x00\x00\x00\x00\x00\x00")
	if err := os.WriteFile(filepath.Join(godotDir, "game.pck"), pck, 0o644); err != nil {
		t.Fatal(err)
	}
	manifest, err := Manifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := manifest.Assets["godot/game.pck"]
	if !ok {
		t.Fatalf("missing godot/game.pck in manifest: %+v", manifest.Assets)
	}
	if entry.Kind != "pck" || entry.Bytes != int64(len(pck)) {
		t.Fatalf("unexpected entry: %+v", entry)
	}
	if err := SaveAssets(dir, manifest); err != nil {
		t.Fatal(err)
	}
	loaded, err := ReadAssets(dir)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Assets["godot/game.pck"].Kind != "pck" {
		t.Fatalf("reloaded kind = %q, want pck", loaded.Assets["godot/game.pck"].Kind)
	}
}
