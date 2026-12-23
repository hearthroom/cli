package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/auth"
)

// One refusal of the account answers for every file: the rest are not sent, the
// report still lists them, and the reason is printed.
func TestMediaUploadStopsWhenTheAccountIsRefused(t *testing.T) {
	intents := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/open/v1/image/list" {
			fmt.Fprint(w, `{"code":0,"data":{"capabilities":{"relativePaths":true}}}`)
			return
		}
		intents++
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, `{"error":"forbidden"}`)
	}))
	defer srv.Close()
	t.Setenv(auth.EnvToken, "tok")
	dir := t.TempDir()
	args := []string{"media", "upload"}
	for i := range 6 {
		name := filepath.Join(dir, fmt.Sprintf("%d.png", i))
		if err := os.WriteFile(name, []byte("image"), 0o600); err != nil {
			t.Fatal(err)
		}
		args = append(args, name)
	}
	args = append(args, "--api", srv.URL, "--config-dir", dir)

	out, _, err := runCLI(t, args...)
	if err == nil || !strings.Contains(err.Error(), "403 forbidden") || !strings.Contains(err.Error(), "5 files were not sent") {
		t.Fatalf("err = %v\n%s", err, out)
	}
	if intents != 1 {
		t.Fatalf("%d intents, want 1", intents)
	}
	out, _, err = runCLI(t, append(args, "--json")...)
	if err == nil {
		t.Fatal("a stopped upload succeeded")
	}
	var report struct {
		Uploads []struct{ File, Error string }
	}
	if e := json.Unmarshal([]byte(out), &report); e != nil || len(report.Uploads) != 6 {
		t.Fatalf("report: %v\n%s", e, out)
	}
	for i, u := range report.Uploads {
		if u.Error == "" || (i > 0) != strings.HasPrefix(u.Error, "not sent") {
			t.Fatalf("entry %d: %+v", i, u)
		}
	}
}
