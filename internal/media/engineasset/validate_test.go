package engineasset

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"strings"
	"testing"
)

func glb(fields string, bin []byte) []byte {
	j := []byte(`{"asset":{"version":"2.0"}` + fields + "}")
	for len(j)%4 != 0 {
		j = append(j, ' ')
	}
	b := append(make([]byte, 20), j...)
	copy(b, "glTF")
	put := binary.LittleEndian.PutUint32
	put(b[4:], 2)
	put(b[12:], uint32(len(j)))
	copy(b[16:], "JSON")
	if bin != nil {
		for len(bin)%4 != 0 {
			bin = append(bin, 0)
		}
		b = binary.LittleEndian.AppendUint32(b, uint32(len(bin)))
		b = append(b, "BIN\x00"...)
		b = append(b, bin...)
	}
	put(b[8:], uint32(len(b)))
	return b
}

func TestModels(t *testing.T) {
	for _, tc := range []struct{ ext, fields, want string }{
		{"glb", "", ""},
		{"vrm", "", "engine_format_invalid"},
		{"glb", `,"extensionsUsed":["ACME_color"]`, ""},
		{"glb", `,"extensionsRequired":["KHR_materials_new"]`, "engine_extension_required"},
		{"glb", `,"extensionsRequired":["KHR_materials_clearcoat","KHR_mesh_quantization"]`, ""},
		{"glb", `,"images":[{"uri":"https://example.org/a.png"}]`, "engine_format_invalid"},
		{"glb", `,"images":[{"uri":"data:image/png;base64,PHN2Zy8+"}]`, "engine_format_invalid"},
		{"glb", `,"nodes":[{"mesh":0}]`, "engine_format_invalid"},
		{"glb", `,"textures":[{"source":1}]`, "engine_format_invalid"},
		{"glb", `,"buffers":[{"byteLength":4,"uri":"data:application/octet-stream;base64,AQIDBA=="}],"bufferViews":[{"buffer":0,"byteLength":5}]`, "engine_format_invalid"},
		{"glb", `,"accessors":[{"type":"SCALAR","componentType":5126,"count":67108864}]`, ""},
		{"glb", `,"accessors":[{"type":"SCALAR","componentType":5126,"count":67108865}]`, "engine_geometry_limit"},
		{"vrm", `,"extensions":{"VRM":{"specVersion":"0.0","meta":{"author":"Test","licenseName":"Other"}}}`, ""},
		{"vrm", `,"extensions":{"VRMC_vrm":{"specVersion":"1.0","meta":{"name":"Test"}}}`, ""},
		{"vrm", `,"extensions":{"VRMC_vrm":{"specVersion":"1.0","meta":{"thumbnailImage":0}}}`, "engine_format_invalid"},
		{"glb", `,"extensions":{"VRMC_vrm":{"specVersion":"1.0","meta":{"allowRedistribution":false}}}`, "engine_rights_denied"},
		{"vrm", `,"extensions":{"VRMC_vrm":{"specVersion":"1.0","meta":{"allowRedistribution":false}}}`, "engine_rights_denied"},
	} {
		got := Validate("a."+tc.ext, glb(tc.fields, nil))
		if got == nil && tc.want != "" || got != nil && got.Reason != tc.want {
			t.Errorf("%s %s: got %v, want %q", tc.ext, tc.fields, got, tc.want)
		}
	}
}

func TestRadiance(t *testing.T) {
	for _, v := range []struct {
		axis, body string
		ok         bool
	}{
		{"-Y 1 +X 1", "abcd", true}, {"+X 1 -Y 2", "abcd\x01\x01\x01\x01", true},
		{"-Y 1 +X 8", "\x02\x02\x00\x08" + strings.Repeat("\x88x", 4), true},
		{"-Y 1 +X 8", "\x02\x02\x00\x08" + strings.Repeat("\x88x", 3), false},
		{"-Y 1 +Y 1", "abcd", false}, {"-Y 1 +X 1", "abcdx", false},
	} {
		b := []byte(fmt.Sprintf("#?RGBE\nFORMAT=32-bit_rle_rgbe\n\n%s\n%s", v.axis, v.body))
		if (Validate("a.hdr", b) == nil) != v.ok {
			t.Error(v.axis, len(v.body))
		}
	}
}

func TestEngineStructure(t *testing.T) {
	for _, fields := range []string{
		`,"nodes":[{"extensions":{"EXT_mesh_gpu_instancing":{"attributes":{"SCALE":1}}}}]`,
		`,"extensions":{"VRMC_vrm":{"specVersion":"1.0","meta":{"allowRedistribution":null}}}`,
		`,"extensions":{"VRMC_vrm":{"specVersion":"1.0","meta":{"allowRedistribution":false,"AllowRedistribution":true}}}`,
		`,"extensions":{"VRMC_vrm":{"specVersion":"1.0","meta":{"allowRedistribution":false,"allowRedistribution":true}}}`,
		`,"extensions":{"EXT_scripts":{}}`,
		`,"buffers":[{"byteLength":4,"uri":"data:application/octet-stream;base64,AQIDBA=="}],"bufferViews":[{"buffer":0,"byteLength":4,"extensions":{"EXT_meshopt_compression":{"buffer":0,"byteLength":4,"count":1,"byteStride":4,"mode":"ATTRIBUTES","filter":"unknown"}}}]`,
	} {
		if Validate("a.glb", glb(fields, nil)) == nil {
			t.Error(fields)
		}
	}
}
func TestEngineKTXBoundaries(t *testing.T) {
	// ETC1S/BasisLZ level with zero declared uncompressed size. No decoder runs.
	b := make([]byte, 177)
	copy(b, "\xabKTX 20\xbb\r\n\x1a\n")
	put := binary.LittleEndian.PutUint32
	for offset, value := range map[int]uint32{16: 1, 20: 16384, 24: 8192, 36: 1, 40: 1, 44: 1, 48: 104, 52: 28, 64: 136, 72: 40, 80: 176, 88: 1, 104: 28} {
		put(b[offset:], value)
	}
	b[116] = 163
	if n, issue := ktx(b); issue != nil || n != textures {
		t.Fatal(n, issue)
	}
	for _, test := range []struct {
		off  int
		val  uint32
		want string
	}{
		{20, 16385, "engine_texture_limit"}, {24, 8193, "engine_texture_limit"}, {80, 140, "engine_format_invalid"}, {84, 0xffffffff, "engine_format_invalid"}, {36, 3, "engine_format_invalid"}, {96, 1, "engine_format_invalid"},
	} {
		altered := append([]byte{}, b...)
		put(altered[test.off:], test.val)
		if issue := Validate("t.ktx2", altered); issue == nil || issue.Reason != test.want {
			t.Error(test, issue)
		}
	}
}
func TestEngineTextureSections(t *testing.T) {
	// Two references to the same inline texture only count once.
	b := make([]byte, 33)
	copy(b, "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	binary.BigEndian.PutUint32(b[16:], 16384)
	binary.BigEndian.PutUint32(b[20:], 8192)
	image := `{"uri":"data:image/png;base64,` + base64.StdEncoding.EncodeToString(b) + `"}`
	if issue := Validate("m.glb", glb(`,"images":[`+image+","+image+"]", nil)); issue != nil {
		t.Fatal(issue)
	}
}

func TestEngineMaterialExtensions(t *testing.T) {
	optional := `,"extensionsUsed":["ACME_demo"],"materials":[{"extensions":{"ACME_demo":{"customTexture":"opaque"}}}]`
	if issue := Validate("material.glb", glb(optional, nil)); issue != nil {
		t.Fatal(issue)
	}
}
func TestEngineMaterialVariantIndices(t *testing.T) {
	fields := `,"extensions":{"KHR_materials_variants":{"variants":[{"name":"v"}]}},"materials":[{}],"accessors":[{"type":"VEC3","componentType":5126,"count":3}],"meshes":[{"primitives":[{"attributes":{"POSITION":0},"extensions":{"KHR_materials_variants":{"mappings":[{"material":%d,"variants":[%d]}]}}}]}]`
	if Validate("a.glb", glb(strings.Replace(fmt.Sprintf(fields, 0, 0), `"variants":[0]`, `"variants":[null]`, 1), nil)) == nil {
		t.Error("null variant")
	}
	for _, v := range [][2]int{{0, 0}, {1, 0}, {0, 1}} {
		if (Validate("a.glb", glb(fmt.Sprintf(fields, v[0], v[1]), nil)) == nil) != (v == [2]int{0, 0}) {
			t.Error(v)
		}
	}
}
