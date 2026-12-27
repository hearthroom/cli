package sync

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/api"
	"github.com/hearthroom/cli/internal/card"
	"github.com/hearthroom/cli/internal/component"
	"github.com/hearthroom/cli/internal/game"
)

const sky = "#?RADIANCE\nFORMAT=32-bit_rle_rgbe\n\n-Y 1 +X 1\n\x10\x10\x10\x80"

func engineFolder(t *testing.T, github bool) *card.Folder {
	t.Helper()
	dir := t.TempDir()
	hosting := `{"assets":"library"}`
	if github {
		hosting = `{"assets":"github","github":{"repo":"example/my-game","ref":"main","root":"assets"}}`
	}
	if err := os.Mkdir(filepath.Join(dir, "assets"), 0755); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		"card.json":      `{"formatVersion":1,"name":"Sky","language":"en","game":{"engine":"dom","tags":[19]},"hosting":` + hosting + "}",
		"rules.json":     `{"pageMode":"sandbox","rules":[{"id":"game-launch","name":"Launch","find":"x","replace":"<script>/*hr:manifest*/{}/*/hr:manifest*/</script>","enabled":true}]}`,
		"definition.md":  "A game",
		"assets/sky.hdr": sky,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	f, err := card.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func engineClient(t *testing.T, respond func(r *http.Request) string) *api.Client {
	t.Helper()
	c := api.New("https://provider.test", "", "fixture", func(context.Context) (string, error) { return "test", nil })
	c.HTTP = &http.Client{Transport: gameRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "provider.test" && r.Header.Get("Authorization") != "" {
			t.Fatal("credentials outside provider")
		}
		body := respond(r)
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	return c
}

func TestEngineGitHubPinAndSignature(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "")
	pin := strings.Repeat("a", 40)
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(sky)))
	for _, tc := range []struct{ enabled, match, dry bool }{{false, true, false}, {true, false, false}, {true, true, true}, {true, true, false}} {
		f := engineFolder(t, true)
		writes, signs, reads := 0, 0, 0
		c := engineClient(t, func(r *http.Request) string {
			if r.Method != "GET" {
				writes++
			}
			switch {
			case r.URL.Path == "/open/v1/image/list":
				if r.URL.Query().Get("kind") != "all" {
					t.Fatal("scope")
				}
				return fmt.Sprintf(`{"data":{"capabilities":{"engineAssetWrites":{"hdr":%t}},"byteQuota":1,"usedBytes":1}}`, tc.enabled)
			case r.URL.Host == "api.github.com" && r.URL.Path == "/repos/example/my-game/commits/main":
				return `{"sha":"` + pin + `"}`
			case r.URL.Host == "raw.githubusercontent.com" && r.URL.Path == "/example/my-game/"+pin+"/assets/sky.hdr":
				reads++
				if !tc.match {
					return sky[:len(sky)-1] + "x"
				}
				return sky
			case strings.HasPrefix(r.URL.Path, "/open/v1/trial-cards/"):
				return `{"roleId":"trial","created":true}`
			case r.URL.Path == "/open/v1/role/author-asset":
				return `{"version":1,"pageMode":"sandbox","rules":[{"find":"x","replace":"<script>/*hr:manifest*/{}/*/hr:manifest*/</script>"}]}`
			case strings.HasSuffix(r.URL.Path, "/relay-signatures"):
				signs++
				var b struct {
					Repo, Commit string
					Files        []struct {
						Path, SHA256 string
						Bytes        int
					}
				}
				if json.NewDecoder(r.Body).Decode(&b) != nil || b.Repo != "example/my-game" || b.Commit != pin || len(b.Files) != 1 || b.Files[0].Path != "assets/sky.hdr" || b.Files[0].SHA256 != hash || b.Files[0].Bytes != len(sky) {
					t.Fatal("bad signing request")
				}
				return fmt.Sprintf(`{"files":[{"path":"assets/sky.hdr","url":"/gh/example/my-game/%s/assets/sky.hdr?h=%s&n=%d&s=%s"}]}`, pin, hash, len(sky), strings.Repeat("s", 43))
			case strings.HasSuffix(r.URL.Path, "/trial/author-asset"):
				data, _ := io.ReadAll(r.Body)
				if !strings.Contains(string(data), "/gh/example/my-game/"+pin+"/assets/sky.hdr") {
					t.Fatal("missing signed URL")
				}
				return `{"version":2,"gameContractVersion":2,"game":{"engine":"dom","tags":[19]},"componentLock":{},"hosting":{"assets":"github"}}`
			}
			t.Fatalf("unexpected request %s %s", r.Method, r.URL)
			return ""
		})
		_, err := Push(t.Context(), c, f, PushOptions{DryRun: tc.dry, SkipMedia: true})
		if (err == nil) != (tc.enabled && tc.match) {
			t.Fatalf("%+v err=%v", tc, err)
		}
		if (!tc.enabled || !tc.match || tc.dry) && writes != 0 {
			t.Fatalf("%+v made %d writes", tc, writes)
		}
		if tc.enabled && reads != 1 {
			t.Fatal("expected one complete verification")
		}
		if tc.enabled && tc.match && !tc.dry && signs != 1 {
			t.Fatal("expected one signature")
		}
	}
}

func TestEngineResumeChecksOwnerPathAndDigest(t *testing.T) {
	for _, mode := range []string{"same", "changed", "removed", "foreign"} {
		f := engineFolder(t, false)
		if err := os.WriteFile(filepath.Join(f.Dir, "assets/alias.hdr"), []byte(sky), 0600); err != nil {
			t.Fatal(err)
		}
		sum := fmt.Sprintf("%x", sha256.Sum256([]byte(sky)))
		prefix := "https://assets.arkolink.com/u/fixture"
		raw := prefix + "/" + game.GamePath("sky.hdr", sum)
		if mode == "foreign" {
			raw = "https://example.org/sky.hdr"
		}
		f.State.GameAssets = map[string]card.Asset{"game/assets/sky.hdr": {SHA256: sum, URL: raw}}
		reads := 0
		c := engineClient(t, func(r *http.Request) string {
			if r.Method != "GET" {
				t.Fatal("unexpected write")
			}
			if r.URL.Path == "/open/v1/image/list" {
				if mode == "removed" {
					return fmt.Sprintf(`{"data":{"libraryPrefix":%q}}`, prefix)
				}
				return fmt.Sprintf(`{"data":{"libraryPrefix":%q,"imageList":[{"imageUrl":%q,"byteSize":%d}],"usedBytes":5,"byteQuota":5}}`, prefix, raw, len(sky))
			}
			if mode == "foreign" || r.URL.String() != raw {
				t.Fatal("untrusted request")
			}
			reads++
			if mode == "changed" {
				return sky[:len(sky)-1] + "X"
			}
			return sky
		})
		_, err := Push(t.Context(), c, f, PushOptions{DryRun: true, SkipMedia: true})
		if (err == nil) != (mode == "same") || mode == "same" && reads != 1 {
			t.Errorf("%s reads=%d err=%v", mode, reads, err)
		}
	}
}

func TestEngineSizeAndUnsupportedBeforeAnyRequest(t *testing.T) {
	for _, github := range []bool{false, true} {
		f := engineFolder(t, github)
		if err := os.Truncate(filepath.Join(f.Dir, "assets/sky.hdr"), game.AssetLimit+1); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(f.Dir, "assets/model.fbx"), []byte("source"), 0600); err != nil {
			t.Fatal(err)
		}
		c := engineClient(t, func(r *http.Request) string { t.Fatal("unexpected request"); return "" })
		for _, opts := range []PushOptions{{}, {DryRun: true}, {SkipMedia: true}, {RefreshManifest: true}} {
			_, err := Push(t.Context(), c, f, opts)
			if err == nil || !strings.Contains(err.Error(), "104857601") || !strings.Contains(err.Error(), "by 1 byte") || !strings.Contains(err.Error(), "model.fbx") {
				t.Errorf("github=%v err=%v", github, err)
			}
		}
	}
}

func TestEnginePushPreflight(t *testing.T) {
	for _, opts := range []PushOptions{{}, {DryRun: true}, {SkipMedia: true}, {DryRun: true, SkipMedia: true}, {Create: true, RefreshManifest: true}} {
		f := engineFolder(t, false)
		writes := 0
		c := api.New("https://provider.test", "", "fixture", func(context.Context) (string, error) { return "test", nil })
		c.HTTP = &http.Client{Transport: gameRoundTrip(func(r *http.Request) (*http.Response, error) {
			if r.Method != "GET" {
				writes++
				return nil, fmt.Errorf("unexpected %s", r.URL.Path)
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"data":{"capabilities":{"engineAssetWrites":{"hdr":true}},"usedBytes":100,"byteQuota":101}}`))}, nil
		})}
		_, err := Push(t.Context(), c, f, opts)
		want := "GitHub"
		if opts.SkipMedia {
			want = "--skip-media"
		}
		if writes != 0 || err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "sky.hdr") {
			t.Errorf("skip=%t dry=%t want %s before writes, got %v writes=%d", opts.SkipMedia, opts.DryRun, want, err, writes)
		}
		if _, err := os.Stat(filepath.Join(f.Dir, game.AssetFile)); !os.IsNotExist(err) {
			t.Error("wrote manifest on rejection")
		}
	}
}

func TestEngineMissingLibraryCopyChangesDryRun(t *testing.T) {
	f := engineFolder(t, false)
	meta, issues := game.Check(f, false)
	if len(issues) != 0 {
		t.Fatal(issues)
	}
	var err error
	meta.Manifest, meta.Inventory, err = game.ScanAssets(f.Dir, true)
	if err != nil {
		t.Fatal(err)
	}
	opts := PushOptions{DryRun: true, game: meta, gameHosting: *meta.Hosting}
	lock := component.EmptyLock()
	lock.Hosting = opts.gameHosting
	f.State.LocalHashes = map[string]string{gameAssetHashKey: card.Digest([]any{meta.Game, meta.ClearGame, meta.ContractVersion, lock, meta.Manifest, []string(nil)})}
	c := engineClient(t, func(r *http.Request) string {
		if r.Method != "GET" || r.URL.Path != "/open/v1/image/list" {
			t.Fatal(r.URL)
		}
		return "{\"data\":{\"capabilities\":{\"engineAssetWrites\":{\"hdr\":true}}}}"
	})
	if err = prepareAssets(t.Context(), c, f, &opts, &PushResult{}); err != nil {
		t.Fatal(err)
	}
	if changed, err := saveGameAuthoring(t.Context(), c, f, "trial", opts); !changed || err != nil {
		t.Fatalf("missing upload lost changed=%t err=%v", changed, err)
	}
}

func TestEngineGitHubPromoStillUsesLibrary(t *testing.T) {
	for _, skip := range []bool{false, true} {
		f := engineFolder(t, true)
		f.Manifest.Extra["game"].(map[string]any)["promoImages"] = []string{"promo/cover.png"}
		if err := os.Mkdir(filepath.Join(f.Dir, "promo"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(f.Dir, "promo/cover.png"), []byte("\x89PNG\r\n\x1a\n"), 0600); err != nil {
			t.Fatal(err)
		}
		c := engineClient(t, func(r *http.Request) string {
			if r.Method != "GET" || r.URL.Path != "/open/v1/image/list" {
				t.Fatalf("continued to %s", r.URL)
			}
			return "{\"data\":{\"byteQuota\":1,\"capabilities\":{\"engineAssetWrites\":{\"hdr\":true}}}}"
		})
		_, err := Push(t.Context(), c, f, PushOptions{SkipMedia: skip})
		want := "Short by 7 bytes"
		if skip {
			want = "--skip-media"
		}
		if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "promo/cover.png") {
			t.Errorf("skip=%t err=%v", skip, err)
		}
	}
}

func TestEngineDryRunReportsGameUpload(t *testing.T) {
	for _, owned := range []bool{false, true} {
		f := engineFolder(t, false)
		c := engineClient(t, func(r *http.Request) string {
			if r.Method != "GET" {
				t.Fatal(r.URL)
			}
			return "{\"data\":{\"capabilities\":{\"engineAssetWrites\":{\"hdr\":true}}}}"
		})
		res, err := Push(t.Context(), c, f, PushOptions{DryRun: true, Create: owned})
		if err != nil || !slices.Contains(res.Changed, gameAssetHashKey) {
			t.Errorf("owned=%t res=%+v err=%v", owned, res, err)
		}
	}
}

func TestEngineQuotaIncludesNamedTextReference(t *testing.T) {
	f := engineFolder(t, false)
	f.Definition = "See assets/info.json"
	if err := os.WriteFile(filepath.Join(f.Dir, "assets/info.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	c := engineClient(t, func(r *http.Request) string {
		if r.Method != "GET" {
			t.Fatal(r.URL)
		}
		return fmt.Sprintf("{\"data\":{\"byteQuota\":%d,\"capabilities\":{\"relativePaths\":true,\"engineAssetWrites\":{\"hdr\":true}}}}", len(sky)+2)
	})
	_, err := Push(t.Context(), c, f, PushOptions{DryRun: true})
	if err == nil || !strings.Contains(err.Error(), "Short by 2 bytes") {
		t.Errorf("missed named copy: %v", err)
	}
}

func TestEngineNamedPathBeforeManifestAndCard(t *testing.T) {
	f := engineFolder(t, false)
	f.Definition = "See assets/sky.hdr"
	f.Manifest.Media.Folder = strings.Repeat(strings.Repeat("a", 80)+"/", 13)
	f.Manifest.Media.Portrait = "assets/portrait.png"
	if err := os.WriteFile(filepath.Join(f.Dir, f.Manifest.Media.Portrait), []byte("\x89PNG\r\n\x1a\n"), 0600); err != nil {
		t.Fatal(err)
	}
	writes := 0
	c := engineClient(t, func(r *http.Request) string {
		if r.Method != "GET" {
			writes++
		}
		if r.URL.Path == "/open/v1/me" {
			return `{"accountNumId":17}`
		}
		if strings.HasSuffix(r.URL.Path, "/ensure") {
			return `{"roleId":"trial","created":true}`
		}
		return "{\"data\":{\"capabilities\":{\"relativePaths\":true,\"engineAssetWrites\":{\"hdr\":true}}}}"
	})
	_, err := Push(t.Context(), c, f, PushOptions{RefreshManifest: true})
	if err == nil || !strings.Contains(err.Error(), "1024 bytes") || !strings.Contains(err.Error(), "assets/sky.hdr") || writes != 0 {
		t.Errorf("err=%v writes=%d", err, writes)
	}
	if _, err := os.Stat(filepath.Join(f.Dir, game.AssetFile)); !os.IsNotExist(err) {
		t.Error("manifest written before named path check")
	}
}

func TestUnityDataManifestAndPushDryRun(t *testing.T) {
	f := engineFolder(t, false)
	// One directory entry named x at offset 33, one payload byte.
	const data = "UnityWebData1.0\x00\x21\x00\x00\x00\x21\x00\x00\x00\x01\x00\x00\x00\x01\x00\x00\x00x!"
	const name = "Stars.data"
	if err := os.WriteFile(filepath.Join(f.Dir, "assets", name), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	m, err := game.Manifest(f.Dir)
	if err != nil {
		t.Fatal(err)
	}
	a := m.Assets[name]
	if a.Kind != "data" || a.Path != name || a.Bytes != int64(len(data)) || a.SHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(data))) {
		t.Fatalf("wrong manifest entry: %+v", a)
	}
	if err := game.SaveAssets(f.Dir, m); err != nil {
		t.Fatal(err)
	}
	for _, enabled := range []bool{false, true} {
		c := engineClient(t, func(r *http.Request) string {
			if r.Method != "GET" {
				t.Fatal("dry run attempted a write", r.Method)
			}
			formats := []string{"image/vnd.radiance"}
			if enabled {
				formats = append(formats, "application/x-unity-web-data")
			}
			b, _ := json.Marshal(formats)
			return fmt.Sprintf("{\"data\":{\"capabilities\":{\"engineAssetWrites\":{\"hdr\":true},\"formats\":%s}}}", b)
		})
		res, err := Push(t.Context(), c, f, PushOptions{DryRun: true})
		if !enabled {
			if err == nil || !strings.Contains(err.Error(), name) || !strings.Contains(err.Error(), "disabled") {
				t.Fatalf("expected write disabled, got %v", err)
			}
			continue
		}
		if err != nil || !strings.Contains(res.AssetReport, name) || !slices.Contains(res.Changed, gameAssetHashKey) {
			t.Fatalf("missing planned upload: %+v %v", res, err)
		}
	}
}
