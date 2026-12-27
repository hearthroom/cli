package game

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const tinyHDR = "#?RADIANCE\nFORMAT=32-bit_rle_rgbe\n\n-Y 1 +X 1\n\x10\x10\x10\x80"

func TestEngineInventory(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "assets"), 0755); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "assets", name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("sun.HDR", tinyHDR)
	m, err := Manifest(dir)
	if err != nil || m.Assets["sun.HDR"].Kind != "data" {
		t.Errorf("missing data asset %+v %v", m, err)
	}
	m.Assets["sun.HDR"] = Asset{Path: "sun.HDR", Kind: "data", Group: "sky", SHA256: strings.Repeat("a", 64), Bytes: int64(len(tinyHDR))}
	if err := SaveAssets(dir, m); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "assets", "sun.HDR")); err != nil {
		t.Fatal(err)
	}
	write("bad.vrm", "wrong")
	write("source.fbx", "source")
	write("world.ktx2", "")
	if err := os.Truncate(filepath.Join(dir, "assets/world.ktx2"), AssetLimit+1); err != nil {
		t.Fatal(err)
	}
	err = CheckAssetManifest(dir)
	for _, want := range []string{"sun.HDR", "sky", "bad.vrm", "source.fbx", "world.ktx2", "104857601", "104857600", "1 byte"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in %v", want, err)
		}
	}
}
func TestEngineCheckWithoutManifest(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "assets"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, ext := range []string{"glb", "vrm", "hdr", "ktx2"} {
		name := "bad." + ext
		if err := os.WriteFile(filepath.Join(dir, "assets", name), []byte("bad"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := CheckAssetManifest(dir); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("untracked %s escaped: %v", name, err)
		}
	}
}
