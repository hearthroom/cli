package engineasset

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"strings"
	"unicode/utf8"
)

type document struct {
	Asset              struct{ Version, MinVersion string }
	ExtensionsRequired []string
	Extensions         map[string]json.RawMessage
	Buffers            []struct {
		ByteLength uint32
		URI        *string
		Extensions struct {
			Mesh struct{ Fallback bool } `json:"EXT_meshopt_compression"`
		}
	}
	BufferViews []view
	Accessors   []accessor
	Images      []struct {
		BufferView *int
		MimeType   string
		URI        *string
	}
	Textures []struct {
		Source, Sampler *int
		Extensions      map[string]structSource
	}
	Samplers, Cameras []json.RawMessage
	Materials         []map[string]any
	Meshes            []struct{ Primitives []primitive }
	Nodes             []struct {
		Mesh, Camera, Skin *int
		Children           []*int
		Extensions         struct {
			Instances *struct{ Attributes map[string]*int } `json:"EXT_mesh_gpu_instancing"`
		}
	}
	Skins []struct {
		Joints                        []*int
		Skeleton, InverseBindMatrices *int
	}
	Scenes     []struct{ Nodes []*int }
	Scene      *int
	Animations []struct {
		Samplers []struct{ Input, Output *int }
		Channels []struct {
			Sampler *int
			Target  struct{ Node *int }
		}
	}
}
type structSource struct{ Source *int }
type primitive struct {
	Attributes        map[string]*int
	Targets           []map[string]*int
	Indices, Material *int
	Extensions        struct {
		Variants *struct {
			Mappings []struct {
				Material *int
				Variants []*int
			}
		} `json:"KHR_materials_variants"`
		Draco json.RawMessage `json:"KHR_draco_mesh_compression"`
	}
}
type optUint32 struct {
	set bool
	val uint32
}

func (o *optUint32) UnmarshalJSON(raw []byte) error {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return json.Unmarshal([]byte(`"null"`), &o.val)
	}
	if err := json.Unmarshal(raw, &o.val); err != nil {
		return err
	}
	o.set = true
	return nil
}

type view struct {
	Buffer                 *int
	ByteOffset, ByteLength uint32
	ByteStride             optUint32
	Extensions             struct {
		Mesh *struct {
			Buffer                                    *int
			ByteOffset, ByteLength, ByteStride, Count uint32
			Mode, Filter                              string
		} `json:"EXT_meshopt_compression"`
	}
}
type accessor struct {
	BufferView                       *int
	ByteOffset, Count, ComponentType uint32
	Type                             string
	Sparse                           *struct {
		Count   uint32
		Indices struct {
			BufferView                *int
			ByteOffset, ComponentType uint32
		}
		Values struct {
			BufferView *int
			ByteOffset uint32
		}
	}
}

func supported(ext string) bool {
	switch ext {
	case "KHR_materials_anisotropy", "KHR_materials_clearcoat", "KHR_materials_diffuse_transmission", "KHR_materials_dispersion", "KHR_materials_emissive_strength", "KHR_materials_ior", "KHR_materials_iridescence", "KHR_materials_pbrSpecularGlossiness", "KHR_materials_sheen", "KHR_materials_specular", "KHR_materials_transmission", "KHR_materials_unlit", "KHR_materials_variants", "KHR_materials_volume",
		"KHR_lights_punctual", "KHR_mesh_quantization", "KHR_texture_transform", "KHR_texture_basisu", "EXT_texture_webp", "EXT_meshopt_compression", "EXT_mesh_gpu_instancing", "VRM", "VRMC_vrm", "VRMC_materials_mtoon", "VRMC_springBone", "VRMC_node_constraint", "VRMC_materials_hdr_emissiveMultiplier":
		return true
	}
	return false
}

// JSON fields used by validators and loaders must be unambiguous. Ignore
// opaque extras; never resolve URIs or execute extension payloads.
func safeJSON(raw []byte) bool {
	if !utf8.Valid(raw) {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var value func(bool) bool
	value = func(opaque bool) bool {
		token, err := dec.Token()
		if err != nil {
			return false
		}
		switch token {
		case json.Delim('{'):
			seen := map[string]bool{}
			for dec.More() {
				k, err := dec.Token()
				key, ok := k.(string)
				// encoding/json matches struct fields case-insensitively. A
				// second spelling must not hide a URI or a permission.
				canonical := key
				if !opaque {
					canonical = strings.ToLower(key)
				}
				if err != nil || !ok || seen[canonical] {
					return false
				}
				seen[canonical] = true
				if !opaque {
					switch key {
					case "scripts", "script", "KHR_xmp_json_ld_script", "KHR_interactivity", "EXT_scripts", "MSFT_audio_emitter", "KHR_audio":
						return false
					}
				}
				if !value(opaque || key == "extras") {
					return false
				}
			}
			_, err = dec.Token()
		case json.Delim('['):
			for dec.More() {
				if !value(opaque) {
					return false
				}
			}
			_, err = dec.Token()
		}
		return err == nil
	}
	return value(false)
}

func model(b []byte, vrm bool) *Issue {
	if len(b) < 20 || string(b[:4]) != "glTF" || u32(b[4:]) != 2 || u32(b[8:]) != uint64(len(b)) {
		return invalid()
	}
	b = b[12:]
	var j, bin []byte
	for i := 0; len(b) > 0; i++ {
		if len(b) < 8 {
			return invalid()
		}
		n := u32(b)
		if n%4 != 0 || n > uint64(len(b)-8) {
			return invalid()
		}
		chunk := b[8 : 8+n]
		switch string(b[4:8]) {
		case "JSON":
			if i != 0 {
				return invalid()
			}
			j = chunk
		case "BIN\x00":
			if i != 1 || n == 0 {
				return invalid()
			}
			bin = chunk
		default:
			if i == 0 {
				return invalid()
			}
		}
		b = b[8+n:]
	}
	var doc document
	if !safeJSON(j) || json.Unmarshal(j, &doc) != nil || doc.Asset.Version != "2.0" || doc.Asset.MinVersion != "" && doc.Asset.MinVersion != "2.0" {
		return invalid()
	}
	for _, ext := range doc.ExtensionsRequired {
		if !supported(ext) {
			return &Issue{Reason: "engine_extension_required", Extension: ext}
		}
	}
	if issue := doc.rights(vrm); issue != nil {
		return issue
	}
	for _, mesh := range doc.Meshes {
		for _, p := range mesh.Primitives {
			if raw := bytes.TrimSpace(p.Extensions.Draco); len(raw) > 0 && !bytes.Equal(raw, []byte("null")) {
				return &Issue{Reason: "engine_extension_required", Extension: "KHR_draco_mesh_compression"}
			}
		}
	}
	if !doc.references() {
		return invalid()
	}
	buffers, issue := doc.layout(bin)
	if issue != nil {
		return issue
	}
	return doc.images(buffers)
}

func hasWrongCaseKey(m map[string]json.RawMessage, exact string) bool {
	lower := strings.ToLower(exact)
	for k := range m {
		if k != exact && strings.ToLower(k) == lower {
			return true
		}
	}
	return false
}

func (doc *document) rights(required bool) *Issue {
	found := false
	for _, key := range []string{"VRM", "VRMC_vrm"} {
		raw, ok := doc.Extensions[key]
		if !ok {
			continue
		}
		var ext map[string]json.RawMessage
		if json.Unmarshal(raw, &ext) != nil || ext == nil ||
			hasWrongCaseKey(ext, "specVersion") || hasWrongCaseKey(ext, "meta") {
			return invalid()
		}
		var specVersion string
		if rawSpec, ok := ext["specVersion"]; !ok || json.Unmarshal(rawSpec, &specVersion) != nil {
			return invalid()
		}
		var meta map[string]json.RawMessage
		if rawMeta, ok := ext["meta"]; !ok || json.Unmarshal(rawMeta, &meta) != nil || meta == nil {
			return invalid()
		}
		if key == "VRM" {
			if hasWrongCaseKey(meta, "licenseName") || hasWrongCaseKey(meta, "texture") ||
				!strings.HasPrefix(specVersion, "0.") || len(specVersion) < 3 {
				return invalid()
			}
			if rawTex, ok := meta["texture"]; ok {
				var tex int
				if bytes.Equal(bytes.TrimSpace(rawTex), []byte("null")) || json.Unmarshal(rawTex, &tex) != nil {
					return invalid()
				}
				if tex != -1 && (tex < 0 || tex >= len(doc.Textures)) {
					return invalid()
				}
			}
			if rawLic, ok := meta["licenseName"]; ok {
				var lic string
				if bytes.Equal(bytes.TrimSpace(rawLic), []byte("null")) || json.Unmarshal(rawLic, &lic) != nil {
					return invalid()
				}
				if lic == "Redistribution_Prohibited" {
					return &Issue{Reason: "engine_rights_denied"}
				}
			}
		} else {
			if hasWrongCaseKey(meta, "allowRedistribution") || hasWrongCaseKey(meta, "thumbnailImage") ||
				specVersion != "1.0" {
				return invalid()
			}
			if rawThumb, ok := meta["thumbnailImage"]; ok {
				var thumb int
				if bytes.Equal(bytes.TrimSpace(rawThumb), []byte("null")) || json.Unmarshal(rawThumb, &thumb) != nil {
					return invalid()
				}
				if thumb < 0 || thumb >= len(doc.Images) {
					return invalid()
				}
			}
			if rawAllow, ok := meta["allowRedistribution"]; ok {
				switch string(bytes.TrimSpace(rawAllow)) {
				case "true":
				case "false":
					return &Issue{Reason: "engine_rights_denied"}
				default:
					return invalid()
				}
			}
		}
		found = true
	}
	if required && !found {
		return invalid()
	}
	return nil
}

func dataURI(uri string) (string, []byte) {
	header, encoded, ok := strings.Cut(uri, ",")
	if !ok || strings.ContainsAny(encoded, "\r\n") || !strings.HasPrefix(header, "data:") || !strings.HasSuffix(header, ";base64") {
		return "", nil
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", nil
	}
	return strings.TrimSuffix(header[5:], ";base64"), data
}

func valid(index *int, n int) bool    { return index != nil && *index >= 0 && *index < n }
func optional(index *int, n int) bool { return index == nil || valid(index, n) }
func indices(list []*int, n int) bool {
	for _, k := range list {
		if !valid(k, n) {
			return false
		}
	}
	return true
}

func (d *document) references() bool {
	if !optional(d.Scene, len(d.Scenes)) {
		return false
	}
	for _, s := range d.Scenes {
		if !indices(s.Nodes, len(d.Nodes)) {
			return false
		}
	}
	for _, node := range d.Nodes {
		if inst := node.Extensions.Instances; inst != nil {
			for _, idx := range inst.Attributes {
				if !valid(idx, len(d.Accessors)) {
					return false
				}
			}
		}
		if !indices(node.Children, len(d.Nodes)) || !optional(node.Mesh, len(d.Meshes)) || !optional(node.Camera, len(d.Cameras)) || !optional(node.Skin, len(d.Skins)) {
			return false
		}
	}
	for _, s := range d.Skins {
		if !indices(s.Joints, len(d.Nodes)) || !optional(s.Skeleton, len(d.Nodes)) || !optional(s.InverseBindMatrices, len(d.Accessors)) {
			return false
		}
	}
	for _, a := range d.Animations {
		for _, s := range a.Samplers {
			if !valid(s.Input, len(d.Accessors)) || !valid(s.Output, len(d.Accessors)) {
				return false
			}
		}
		for _, c := range a.Channels {
			if !valid(c.Sampler, len(a.Samplers)) || !optional(c.Target.Node, len(d.Nodes)) {
				return false
			}
		}
	}
	var variants struct{ Variants []json.RawMessage }
	if raw, ok := d.Extensions["KHR_materials_variants"]; ok && json.Unmarshal(raw, &variants) != nil {
		return false
	}
	for _, mesh := range d.Meshes {
		if len(mesh.Primitives) == 0 {
			return false
		}
		for _, p := range mesh.Primitives {
			if len(p.Attributes) == 0 || !optional(p.Indices, len(d.Accessors)) || !optional(p.Material, len(d.Materials)) {
				return false
			}
			for _, attr := range append(p.Targets, p.Attributes) {
				for _, a := range attr {
					if !valid(a, len(d.Accessors)) {
						return false
					}
				}
			}
			if v := p.Extensions.Variants; v != nil {
				if len(v.Mappings) == 0 {
					return false
				}
				for _, m := range v.Mappings {
					if !valid(m.Material, len(d.Materials)) || len(m.Variants) == 0 || !indices(m.Variants, len(variants.Variants)) {
						return false
					}
				}
			}
		}
	}
	for _, m := range d.Materials {
		if !materialRefs(m, len(d.Textures)) {
			return false
		}
	}
	return true
}

func materialRefs(m map[string]any, count int) bool {
	for key, item := range m {
		if key == "extras" {
			continue
		}
		nested, _ := item.(map[string]any)
		if key == "extensions" {
			for ext, fields := range nested {
				if !supported(ext) {
					continue
				}
				body, _ := fields.(map[string]any)
				if !materialRefs(body, count) {
					return false
				}
			}
			continue
		}
		if strings.HasSuffix(key, "Texture") {
			idx, ok := nested["index"].(float64)
			if !ok || idx < 0 || idx >= float64(count) || float64(int(idx)) != idx {
				return false
			}
		} else if !materialRefs(nested, count) {
			return false
		}
	}
	return true
}
