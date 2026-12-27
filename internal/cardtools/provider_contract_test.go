package cardtools_test

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

var providerJSONNumImport = regexp.MustCompile(`"[^"]+/internal/platform/jsonnum"`)

func TestProviderCardToolsContract(t *testing.T) {
	source := os.Getenv("HEARTHROOM_PROVIDER_SOURCE")
	if source == "" {
		t.Skip("HEARTHROOM_PROVIDER_SOURCE not set; cross-repository validator source agreement not checked")
	}
	provider, err := os.ReadFile(filepath.Join(source, "internal/service/cardtools/tools.go"))
	if err != nil {
		t.Fatal(err)
	}
	local, err := os.ReadFile("tools.go")
	if err != nil {
		t.Fatal(err)
	}
	normalized := providerJSONNumImport.ReplaceAll(provider, []byte(`"github.com/hearthroom/cli/internal/jsonnum"`))
	if !bytes.Equal(normalized, local) {
		t.Fatal("CLI and Provider card-tool validators differ")
	}
	providerJSONNum, err := os.ReadFile(filepath.Join(source, "internal/platform/jsonnum/jsonnum.go"))
	if err != nil {
		t.Fatal(err)
	}
	localJSONNum, err := os.ReadFile("../jsonnum/jsonnum.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, snippet := range []string{
		"maxExponent = 308",
		"minExponent = -324",
		"maxExpansion = 256 << 10",
		extractFunc(t, providerJSONNum, "func Bounded("),
		extractFunc(t, providerJSONNum, "func numberByte("),
	} {
		if !bytes.Contains(localJSONNum, []byte(snippet)) {
			t.Fatalf("CLI jsonnum diverges from Provider jsonnum on:\n%s", snippet)
		}
	}
}

func extractFunc(t *testing.T, src []byte, prefix string) string {
	t.Helper()
	start := bytes.Index(src, []byte(prefix))
	if start < 0 {
		t.Fatalf("missing %q in provider jsonnum", prefix)
	}
	end := bytes.Index(src[start:], []byte("\n}\n"))
	if end < 0 {
		if bytes.HasSuffix(src[start:], []byte("\n}")) {
			return string(src[start:])
		}
		t.Fatalf("unterminated %q in provider jsonnum", prefix)
	}
	return string(src[start : start+end+2])
}
