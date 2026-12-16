package card

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCardModelLoadBuildAndPull(t *testing.T) {
	dir := t.TempDir()
	manifest := `{"formatVersion": 1, "name": "Dungeon", "model": {"prefer": ["deepseek-v4-flash", "Gemini"]}}`
	if err := os.WriteFile(filepath.Join(dir, ManifestFile), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := &CardModel{Prefer: []string{"deepseek-v4-flash", "Gemini"}}
	if !reflect.DeepEqual(f.Manifest.Model, want) || f.Manifest.Extra["model"] != nil {
		t.Fatalf("loaded = %+v (extra %v)", f.Manifest.Model, f.Manifest.Extra)
	}
	p, err := f.Build(nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := p.Card["model"].(*CardModel); !reflect.DeepEqual(got, want) {
		t.Fatalf("payload model = %#v", p.Card["model"])
	}

	// Absent key omits model from payload.
	f.Manifest.Model = nil
	if p2, _ := f.Build(nil); p2.Card["model"] != nil {
		t.Fatalf("absent model sent %#v", p2.Card["model"])
	}

	// Empty object `{}` sends empty map to clear server model.prefer.
	f.Manifest.Model = &CardModel{}
	p3, _ := f.Build(nil)
	if got, ok := p3.Card["model"].(map[string]any); !ok || len(got) != 0 {
		t.Fatalf("empty model should clear via {}, got %#v", p3.Card["model"])
	}

	// Pull round-trip preserves model.prefer.
	pulled := FromRemote(t.TempDir(), RemoteDetail{RoleName: "Dungeon", Model: want}, "", "", nil, nil)
	if err := pulled.Save(); err != nil {
		t.Fatal(err)
	}
	back, err := Load(pulled.Dir)
	if err != nil || !reflect.DeepEqual(back.Manifest.Model, want) {
		t.Fatalf("pull round trip = %+v err=%v", back.Manifest.Model, err)
	}
}

func TestCheckCardModelAndContextModelPrefer(t *testing.T) {
	if got := CheckCardModel(nil); len(got) != 0 {
		t.Fatalf("nil should pass: %v", got)
	}
	if got := CheckCardModel(&CardModel{}); len(got) != 0 {
		t.Fatalf("empty clear should pass: %v", got)
	}
	if got := CheckCardModel(&CardModel{Prefer: []string{"deepseek-v4-flash", "Gemini"}}); len(got) != 0 {
		t.Fatalf("valid prefer failed: %v", got)
	}
	for want, bad := range map[string][]string{
		"1 to 5":     {},
		"at most 5":  {"a", "b", "c", "d", "e", "f"},
		"duplicate":  {"deepseek", "DeepSeek"},
		"whitespace": {" bad"},
	} {
		got := CheckCardModel(&CardModel{Prefer: bad})
		if len(got) == 0 || !strings.Contains(strings.Join(got, "; "), want) {
			t.Fatalf("bad=%v: got %v, want %q", bad, got, want)
		}
	}
	ctxs := []json.RawMessage{
		json.RawMessage(`{"id":"settle","model":{"prefer":["deepseek-v4-flash","deepseek-v4-flash"]}}`),
	}
	if got := CheckContextModelPrefer(ctxs); len(got) == 0 || !strings.Contains(got[0], "contexts/settle.json") {
		t.Fatalf("expected context prefer duplicate error, got %v", got)
	}
}
