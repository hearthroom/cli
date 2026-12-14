package component

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestInstallKeepsLockAndFilesTogether(t *testing.T) {
	dir := t.TempDir()
	const content = "export const seed = 1\n"
	item := Locked{
		ID: "official/replay", Version: "1.0.0", Source: "github:hearthroom/components",
		Commit:         "1111111111111111111111111111111111111111",
		ManifestSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("manifest"))),
		Dir:            "assets/components/official/replay@1.0.0",
		Files:          []LockFileEntry{{Path: "dist/index.mjs", SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(content)))}},
	}
	payload := Package{Lock: item, Files: map[string][]byte{"dist/index.mjs": []byte(content)}}
	lock := EmptyLock()
	lock.Set([]Locked{item})
	bad := lock
	bad.Version = 2
	if err := Install(dir, bad, []Package{payload}); err == nil {
		t.Fatal("invalid lock accepted")
	}
	if _, err := os.Stat(filepath.Join(dir, item.Dir)); !os.IsNotExist(err) {
		t.Fatalf("install directory after invalid lock: %v", err)
	}
	if err := Install(dir, lock, []Package{payload}); err != nil {
		t.Fatal(err)
	}
	if err := VerifyLock(dir, lock); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, item.Dir, "dist/index.mjs"), []byte("edited locally"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Install(dir, lock, []Package{payload}); err == nil {
		t.Fatal("modified local file was accepted")
	}
	data, err := os.ReadFile(filepath.Join(dir, item.Dir, "dist/index.mjs"))
	if err != nil || string(data) != "edited locally" {
		t.Fatalf("local edit: %q, %v", data, err)
	}
}

func TestLegacyLockRequiresMatchingAuthorReadback(t *testing.T) {
	dir := t.TempDir()
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte("fixture")))
	lock := EmptyLock()
	lock.Set([]Locked{{
		ID: "gh/core", Version: "1.0.0", Source: "github:fixtures/old-source", Commit: "1111111111111111111111111111111111111111",
		ManifestSHA256: hash, Dir: "assets/components/gh/core@1.0.0", Files: []LockFileEntry{{Path: "dist/index.mjs", SHA256: hash}},
	}})
	raw, err := json.Marshal(lock)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeExistingLock(raw); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, LockFile), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadLock(dir); err == nil {
		t.Fatal("new local gh entry was accepted")
	}
	if err := os.Mkdir(filepath.Join(dir, ".hearthroom"), 0o700); err != nil {
		t.Fatal(err)
	}
	state := fmt.Sprintf(`{"legacyGameLockDigest":%q}`, LockDigest(lock))
	if err := os.WriteFile(filepath.Join(dir, ".hearthroom", "state.json"), []byte(state), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadLock(dir); err != nil {
		t.Fatal(err)
	}
}
