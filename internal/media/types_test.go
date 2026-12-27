package media

import (
	"context"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hearthroom/cli/internal/api"
)

// uploadServer records the Content-Type of the multipart file part.
func uploadServer(t *testing.T, status int, body string) (*api.Client, *atomic.Int32, *atomic.Value) {
	t.Helper()
	var calls atomic.Int32
	var partType atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/open/v1/image/upload" {
			http.NotFound(w, r)
			return
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Error(err)
			return
		}
		fhs := r.MultipartForm.File["file"]
		if len(fhs) != 1 {
			t.Errorf("file parts: %d", len(fhs))
			return
		}
		partType.Store(fhs[0].Header.Get("Content-Type") + "|" + fhs[0].Filename)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	c := api.New(srv.URL, srv.URL, "test", func(context.Context) (string, error) { return "tok", nil })
	return c, &calls, &partType
}

func writeFile(t *testing.T, name string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestUploadDeclaresTypeFromExtension(t *testing.T) {
	ok := `{"code":0,"data":{"imageId":1,"imageUrl":"https://cdn.test/x"}}`
	for name, want := range map[string]string{
		"app.js":       "text/javascript",
		"mod.mjs":      "text/javascript",
		"engine.wasm":  "application/wasm",
		"game.pck":     "application/x-godot-pck",
		"state.json":   "application/json",
		"icon.svg":     "image/svg+xml",
		"clip.mp4":     "video/mp4",
		"Font.WOFF2":   "font/woff2",
		"photo.jpg":    "image/jpeg",
		"theme.ogg":    "audio/ogg",
		"notes.txt":    "application/octet-stream",
		"no-extension": "application/octet-stream",
	} {
		t.Run(name, func(t *testing.T) {
			c, _, part := uploadServer(t, 200, ok)
			if _, err := Upload(context.Background(), c, writeFile(t, name), "", ""); err != nil {
				t.Fatal(err)
			}
			if got := part.Load(); got != want+"|"+name {
				t.Fatalf("part: %v, want %s|%s", got, want, name)
			}
		})
	}
}

func TestUploadRefusesQuickTimeBeforeSending(t *testing.T) {
	c, calls, _ := uploadServer(t, 200, `{}`)
	_, err := Upload(context.Background(), c, writeFile(t, "clip.MOV"), "", "")
	if err == nil || !strings.Contains(err.Error(), "export it as MP4") {
		t.Fatalf("want export-as-MP4 error, got %v", err)
	}
	if calls.Load() != 0 {
		t.Fatalf("sent %d requests", calls.Load())
	}
}

// A QuickTime file renamed to .mp4 is still refused by the server; the
// author gets the same advice.
func TestUploadExplainsServerQuickTimeRefusal(t *testing.T) {
	c, _, _ := uploadServer(t, 400, `{"error":"invalid_param","detail":{"reason":"quicktime","use":"video/mp4"}}`)
	_, err := Upload(context.Background(), c, writeFile(t, "clip.mp4"), "", "")
	if err == nil || err.Error() != quickTimeMessage("clip.mp4") {
		t.Fatalf("got %v", err)
	}
}

func TestEngineTypes(t *testing.T) {
	for name, want := range map[string]string{"sky.HDR": "image/vnd.radiance", "world.glb": "model/gltf-binary", "face.VRM": "application/x-vrm", "wall.ktx2": "image/ktx2"} {
		if got := ContentType(name); got != want {
			t.Errorf("%s got %s, want %s", name, got, want)
		}
	}
}

func TestEngineRightsSummary(t *testing.T) {
	for _, policy := range []string{"", `,"allowRedistribution":false`, `,"allowRedistribution":true`} {
		j := []byte(`{"asset":{"version":"2.0"},"extensions":{"VRMC_vrm":{"specVersion":"1.0","meta":{"authors":["Artist"],"contactInformation":"PRIVATE","commercialUsage":"personalNonProfit"` + policy + `}}}}`)
		for len(j)%4 != 0 {
			j = append(j, ' ')
		}
		b := append(make([]byte, 20), j...)
		copy(b, "glTF")
		put := binary.LittleEndian.PutUint32
		put(b[4:], 2)
		put(b[8:], uint32(len(b)))
		put(b[12:], uint32(len(j)))
		copy(b[16:], "JSON")
		for _, name := range []string{"model.glb", "avatar.vrm"} {
			text, err := ValidateEngine(name, b)
			if strings.Contains(policy, "false") != (err != nil) || !strings.Contains(text, "Artist") || strings.Contains(text, "PRIVATE") || !strings.Contains(text, "personalNonProfit") || (policy == "") != strings.Contains(text, "default false") {
				t.Errorf("%s policy %s report %q err %v", name, policy, text, err)
			}
		}
	}
}

func TestEngineRightsBlocksVRM0RedistributionProhibited(t *testing.T) {
	j := []byte(`{"asset":{"version":"2.0"},"extensions":{"VRM":{"specVersion":"0.0","meta":{"author":"Creator","licenseName":"Redistribution_Prohibited"}}}}`)
	for len(j)%4 != 0 {
		j = append(j, ' ')
	}
	b := append(make([]byte, 20), j...)
	copy(b, "glTF")
	put := binary.LittleEndian.PutUint32
	put(b[4:], 2)
	put(b[8:], uint32(len(b)))
	put(b[12:], uint32(len(j)))
	copy(b[16:], "JSON")
	for _, name := range []string{"model.glb", "avatar.vrm"} {
		text, err := ValidateEngine(name, b)
		if err == nil || !strings.Contains(err.Error(), "engine_rights_denied") {
			t.Fatalf("%s: err=%v, want engine_rights_denied", name, err)
		}
		if !strings.Contains(text, "Redistribution_Prohibited") || !strings.Contains(text, "Creator") {
			t.Fatalf("%s: terms=%q, want VRM 0.x summary", name, text)
		}
	}
}

func TestEngineDracoActionableMessage(t *testing.T) {
	j := []byte(`{"asset":{"version":"2.0"},"extensionsUsed":["KHR_draco_mesh_compression"],"buffers":[{"byteLength":12}],"bufferViews":[{"buffer":0,"byteOffset":0,"byteLength":12}],"accessors":[{"bufferView":0,"componentType":5126,"count":1,"type":"VEC3"}],"meshes":[{"primitives":[{"attributes":{"POSITION":0},"extensions":{"KHR_draco_mesh_compression":{"bufferView":0,"attributes":{"POSITION":0}}}}]}]}`)
	for len(j)%4 != 0 {
		j = append(j, ' ')
	}
	bin := make([]byte, 12)
	b := append(make([]byte, 20), j...)
	binHdr := make([]byte, 8)
	binary.LittleEndian.PutUint32(binHdr[0:], uint32(len(bin)))
	copy(binHdr[4:], "BIN\x00")
	b = append(b, binHdr...)
	b = append(b, bin...)
	copy(b, "glTF")
	binary.LittleEndian.PutUint32(b[4:], 2)
	binary.LittleEndian.PutUint32(b[8:], uint32(len(b)))
	binary.LittleEndian.PutUint32(b[12:], uint32(len(j)))
	copy(b[16:], "JSON")

	_, err := ValidateEngine("scene.glb", b)
	if err == nil || !strings.Contains(err.Error(), "KHR_draco_mesh_compression") || !strings.Contains(err.Error(), "meshopt") || !strings.Contains(err.Error(), "npx @gltf-transform/cli meshopt") {
		t.Fatalf("want actionable Draco->meshopt message, got %v", err)
	}
}

func TestUnityDataPreflight(t *testing.T) {
	if got := ContentType("Stars.DATA"); got != "application/x-unity-web-data" {
		t.Errorf("MIME %q", got)
	}
	// Two one-byte names. The second range ends exactly at EOF.
	b := make([]byte, 48)
	copy(b, "UnityWebData1.0\x00")
	for i, v := range []uint32{46, 46, 1, 1} {
		binary.LittleEndian.PutUint32(b[16+4*i:], v)
	}
	b[32] = 'a'
	for i, v := range []uint32{47, 1, 1} {
		binary.LittleEndian.PutUint32(b[33+4*i:], v)
	}
	b[45] = 'b'
	if _, err := ValidateEngine("Stars.DATA", b); err != nil {
		t.Errorf("valid data: %v", err)
	}
	for _, c := range []struct {
		at    int
		value uint32
	}{{0, 0}, {16, 20}, {16, 49}, {16, 45}, {33, 45}, {37, 0xffffffff}, {41, 0}, {41, 2}} {
		bad := append([]byte(nil), b...)
		binary.LittleEndian.PutUint32(bad[c.at:], c.value)
		if _, err := ValidateEngine("Stars.data", bad); err == nil {
			t.Errorf("accepted invalid directory at %d: %d", c.at, c.value)
		}
	}
	local := filepath.Join(t.TempDir(), "Stars.data")
	if err := os.WriteFile(local, b, 0600); err != nil {
		t.Fatal(err)
	}
	if f := InspectPath(local, "renamed.json", ""); f.Problem == nil {
		t.Error("accepted renamed data")
	}
	for _, ext := range []string{".data.gz", ".DATA.Br", ".data.unityweb"} {
		f := InspectPath(local, "Stars"+ext, "")
		if f.Problem == nil || !strings.Contains(f.Problem.Error(), "Compression Format") {
			t.Errorf("no export guidance for %s: %v", ext, f.Problem)
		}
	}
}
