package cli

import (
	"encoding/json"
	"fmt"
	"io"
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

func TestEngineBatchPreflight(t *testing.T) {
	for _, tc := range []struct{ caps, body, reason string }{
		{"{}", engineHDR, "engine_write_disabled"},
		{`{"engineAssetWrites":{"hdr":true}}`, "bad", "engine_format_invalid"},
		{`{"engineAssetWrites":{"hdr":true}}`, engineHDR, "GitHub"},
	} {
		writes := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "GET" {
				fmt.Fprintf(w, `{"data":{"capabilities":%s,"usedBytes":99,"byteQuota":100}}`, tc.caps)
				return
			}
			writes++
			http.Error(w, "unexpected", 400)
		}))
		t.Setenv(auth.EnvToken, "test")
		dir := t.TempDir()
		a, b := filepath.Join(dir, "first.png"), filepath.Join(dir, "last.hdr")
		writeFile(t, a, "a")
		writeFile(t, b, tc.body)
		_, _, err := runCLI(t, "media", "upload", a, b, "--api", srv.URL, "--config-dir", dir)
		srv.Close()
		if writes != 0 || err == nil || !strings.Contains(err.Error(), tc.reason) || !strings.Contains(err.Error(), "last.hdr") {
			t.Errorf("want %s before writes, got %v and %d writes", tc.reason, err, writes)
		}
	}
}

const engineHDR = "#?RADIANCE\nFORMAT=32-bit_rle_rgbe\n\n-Y 1 +X 1\n\x10\x10\x10\x80"

func TestEngineUploadAndNoRoleImage(t *testing.T) {
	t.Setenv(auth.EnvToken, "test")
	dir := t.TempDir()
	file := filepath.Join(dir, "env.hdr")
	writeFile(t, file, engineHDR)
	intents, puts, completes := 0, 0, 0
	var base string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/open/v1/image/list":
			fmt.Fprint(w, `{"data":{"capabilities":{"engineAssetWrites":{"hdr":true},"relativePaths":true}}}`)
		case "/open/v1/image/uploadIntent":
			intents++
			var b struct {
				ContentType string
				ByteSize    int
			}
			if json.NewDecoder(r.Body).Decode(&b) != nil || b.ContentType != "image/vnd.radiance" || b.ByteSize != len(engineHDR) {
				t.Error("invalid intent")
			}
			fmt.Fprintf(w, `{"data":{"uploadId":"x","uploadUrl":"%s/staged","contentType":"image/vnd.radiance"}}`, base)
		case "/staged":
			puts++
			data, _ := io.ReadAll(r.Body)
			if string(data) != engineHDR || r.Header.Get("Authorization") != "" {
				t.Error("incorrect staging request")
			}
		case "/open/v1/image/uploadComplete":
			completes++
			fmt.Fprint(w, `{"data":{"imageUrl":"https://cdn.test/env.hdr","kind":"data"}}`)
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	base = srv.URL
	args := []string{"media", "upload", file, "--api", base, "--config-dir", dir}
	for _, flags := range [][]string{{"--role", "trial"}, {"--path", "env.png"}} {
		if _, _, err := runCLI(t, append(args, flags...)...); err == nil {
			t.Errorf("accepted %v", flags)
		}
	}
	if _, _, err := runCLI(t, args...); err != nil {
		t.Fatal(err)
	}
	if intents != 1 || puts != 1 || completes != 1 {
		t.Fatalf("intent=%d put=%d complete=%d", intents, puts, completes)
	}
}

func TestEngineBatchRenamedAndUnsupported(t *testing.T) {
	t.Setenv(auth.EnvToken, "test")
	dir := t.TempDir()
	writes := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			writes++
		}
		fmt.Fprint(w, `{"data":{"capabilities":{"engineAssetWrites":{"hdr":true}}}}`)
	}))
	defer srv.Close()
	args := []string{"media", "upload", "--config-dir", dir, "--api", srv.URL}
	for _, name := range []string{"sky.hdr", "renamed.png", "source.fbx"} {
		file := filepath.Join(dir, name)
		body := engineHDR
		if name == "source.fbx" {
			body = "source"
		}
		writeFile(t, file, body)
		args = append(args, file)
	}
	_, _, err := runCLI(t, args...)
	if writes != 0 || err == nil || !strings.Contains(err.Error(), "renamed.png") || !strings.Contains(err.Error(), "source.fbx") {
		t.Fatalf("writes=%d err=%v", writes, err)
	}
}
