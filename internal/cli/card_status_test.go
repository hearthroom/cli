package cli

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/api"
	"github.com/hearthroom/cli/internal/card"
	"github.com/hearthroom/cli/internal/sync"
)

func TestTrialStatusAfterPictureUpdateFails(t *testing.T) {
	for _, previous := range []string{"first picture", "replacement"} {
		t.Run(previous, func(t *testing.T) {
			cfg := authTestEnv(t)
			mux := http.NewServeMux()
			mux.HandleFunc("GET /open/v1/role/detail", func(w http.ResponseWriter, _ *http.Request) {
				w.Write([]byte(`{"language":"en"}`))
			})
			mux.HandleFunc("PUT /open/v1/trial-cards/key", func(w http.ResponseWriter, _ *http.Request) {
				w.Write([]byte(`{"roleId":"r","sections":{}}`))
			})
			attempts := 0
			mux.HandleFunc("POST /open/v1/role/r/document", func(w http.ResponseWriter, _ *http.Request) {
				attempts++
				if attempts == 1 {
					http.Error(w, "rejected", http.StatusBadRequest)
				}
			})
			srv := httptest.NewServer(mux)
			defer srv.Close()
			client := api.New(srv.URL, srv.URL, "test", func(context.Context) (string, error) { return "test", nil })
			dir := ratingFolder(t, card.State{Target: "trial", RoleID: "r", TrialKey: "key", API: srv.URL})
			f, err := card.Load(dir)
			if err != nil {
				t.Fatal(err)
			}
			check := func(changed bool) {
				t.Helper()
				out, stderr, err := runCLI(t, "card", "status", dir, "--config-dir", cfg)
				if err != nil || strings.Contains(out+stderr, "Changed since last push: card") != changed {
					t.Errorf("status changed=%v: %v, %s%s", changed, err, out, stderr)
				}
			}
			f.Manifest.Media.Portrait = ""
			if err := f.Save(); err != nil {
				t.Fatal(err)
			}
			if _, err := sync.Push(t.Context(), client, f, sync.PushOptions{}); err != nil {
				t.Fatal(err)
			}
			if previous == "replacement" {
				f.State.LocalHashes["media"] = card.Digest(map[string]any{"roleAvatar": "https://cdn.test/old.png"})
				if err := f.SaveState(); err != nil {
					t.Fatal(err)
				}
			}
			check(false) // No pictures to send, even with a past media digest.
			// The image upload has completed. Applying its URL to the trial role fails.
			f.Manifest.Media.Background = "assets/cover.png"
			path := filepath.Join(dir, f.Manifest.Media.Background)
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			writeFile(t, path, "cover")
			sum, err := card.FileDigest(path)
			if err != nil {
				t.Fatal(err)
			}
			f.State.CardImagesRoleID = f.State.RoleID
			f.State.CardImages = map[string]card.Asset{"roleBackground": {URL: "https://cdn.test/new.png", SHA256: sum}}
			if err := f.Save(); err != nil {
				t.Fatal(err)
			}
			if _, err := sync.Push(t.Context(), client, f, sync.PushOptions{}); err == nil || !strings.Contains(err.Error(), "set card media") {
				t.Fatalf("expected picture update failure, got %v", err)
			}
			check(true)
			if _, err := sync.Push(t.Context(), client, f, sync.PushOptions{}); err != nil {
				t.Fatal(err)
			}
			check(false)
			delete(f.State.LocalHashes, "media")
			if err := f.SaveState(); err != nil {
				t.Fatal(err)
			}
			check(false) // Older state with a matching card and no separate media digest.
		})
	}
}
