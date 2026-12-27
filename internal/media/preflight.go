package media

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/hearthroom/cli/internal/media/engineasset"
)

const FileLimit = 100 << 20

const GitHubAdvice = `For large game assets you may use a public GitHub repository. Anyone can download these files. Confirm redistribution rights and publish only the assets. Merge into card.json without replacing other fields: {"hosting":{"assets":"github","github":{"repo":"example/my-game","ref":"main","root":"assets"}}}. Replace example/my-game, then run hearthroom game check my-game. Both sources keep the 100 MiB file limit.`

func EngineFormat(name string) string {
	switch ext := strings.ToLower(filepath.Ext(name)); ext {
	case ".glb", ".vrm", ".ktx2", ".hdr", ".data":
		return ext[1:]
	}
	return ""
}

// FileCheck belongs to the local report only. In particular, license terms
// must never enter a card, upload request, manifest or resume file.
type FileCheck struct {
	Path, Group   string
	Bytes         int64
	SHA256, Terms string
	Problem       error
}

func printable(r rune) rune {
	if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
		return '�'
	}
	return r
}
func (f FileCheck) String() string {
	s := fmt.Sprintf("%s [%s] %d bytes", strings.Map(printable, f.Path), strings.Map(printable, f.Group), f.Bytes)
	if f.Terms != "" {
		s += " " + f.Terms
	}
	if f.Problem != nil {
		s += " — " + f.Problem.Error()
	}
	return s
}

func SizeError(size, limit int64) error {
	if limit <= 0 || limit > FileLimit {
		limit = FileLimit
	}
	if size > limit {
		return fmt.Errorf("exceeds %d bytes by %d bytes. Reduce textures or geometry and re-export. Both sources enforce the 100 MiB limit", limit, size-limit)
	}
	if size == 0 {
		return errors.New("empty file. Export the complete asset again")
	}
	return nil
}

// Inspect reads from the caller's already confined descriptor. Only the
// structured binary formats need the whole file in memory.
func (f *FileCheck) Inspect(file *os.File) {
	st, err := file.Stat()
	if err != nil {
		f.Problem = err
		return
	}
	if !st.Mode().IsRegular() {
		f.Problem = errors.New("use a regular file")
		return
	}
	f.Bytes = st.Size()
	if err := SizeError(f.Bytes, FileLimit); err != nil {
		f.Problem = err
		return
	}
	if isQuickTimeName(f.Path) {
		f.Problem = errors.New(quickTimeMessage(f.Path))
		return
	}
	if compressedUnityData(f.Path) {
		f.Problem = errors.New(unityExportAdvice)
		return
	}
	hash := sha256.New()
	r := io.TeeReader(io.LimitReader(file, f.Bytes+1), hash)
	var n int64
	if EngineFormat(f.Path) != "" {
		var data []byte
		data, err = io.ReadAll(r)
		n = int64(len(data))
		if err == nil {
			f.Terms, err = ValidateEngine(f.Path, data)
		}
	} else {
		// A declared image or script must not hide a renamed engine export.
		var header [len(unityMagic)]byte
		count, readErr := file.ReadAt(header[:], 0)
		if readErr != nil && readErr != io.EOF {
			f.Problem = readErr
			return
		}
		signature := string(header[:count])
		if signature == unityMagic {
			f.Problem = errors.New("use the .data extension for Unity Web data")
			return
		}
		if strings.HasPrefix(signature, "glTF\x02\x00\x00\x00") || strings.HasPrefix(signature, "#?RADIANCE") || strings.HasPrefix(signature, "#?RGBE") || strings.HasPrefix(signature, "\xabKTX 20\xbb\r\n\x1a\n") {
			f.Problem = errors.New("engine_format_invalid — use the correct GLB, VRM, KTX2 or HDR extension before uploading")
			return
		}
		n, err = io.Copy(io.Discard, r)
	}
	if err != nil {
		f.Problem = err
		return
	}
	if n != f.Bytes {
		f.Problem = errors.New("file changed during inspection. Retry after the export finishes")
		return
	}
	f.SHA256 = fmt.Sprintf("%x", hash.Sum(nil))
}

func ValidateEngine(name string, data []byte) (string, error) {
	if err := SizeError(int64(len(data)), FileLimit); err != nil {
		return "", err
	}
	if EngineFormat(name) == "data" {
		return "", validateUnityData(data)
	}
	issue := engineasset.Validate(name, data)
	terms := ""
	if (issue == nil || issue.Reason == "engine_rights_denied") && (EngineFormat(name) == "glb" || EngineFormat(name) == "vrm") {
		terms = licenseSummary(data)
	}
	if issue == nil {
		return terms, nil
	}
	switch issue.Reason {
	case "engine_extension_required":
		if issue.Extension == "KHR_draco_mesh_compression" {
			return terms, errors.New("Draco compression (KHR_draco_mesh_compression) is not supported yet — turn off Draco when exporting, or switch to meshopt (e.g. npx @gltf-transform/cli meshopt input.glb output.glb)")
		}
		return terms, fmt.Errorf("%s — export without required extension %q", issue.Reason, issue.Extension)
	case "engine_texture_limit", "engine_geometry_limit":
		unit := "bytes"
		if issue.Limit == 16384 {
			unit = "pixels"
		}
		return terms, fmt.Errorf("%s — estimated %d %s, limit %d, over by %d. Reduce texture dimensions or mesh detail and re-export", issue.Reason, issue.Estimated, unit, issue.Limit, issue.Estimated-min(issue.Estimated, issue.Limit))
	case "engine_rights_denied":
		return terms, errors.New("engine_rights_denied — redistribution is explicitly prohibited. Use an asset licensed for redistribution")
	}
	return terms, fmt.Errorf("%s — re-export a complete self-contained %s file with the correct extension", issue.Reason, EngineFormat(name))
}

// Only extract author-facing fields from the validated GLB JSON chunk.
// Marshal as text to escape terminal controls and avoid rendering markup.
func licenseSummary(b []byte) string {
	if len(b) < 20 {
		return ""
	}
	n := binary.LittleEndian.Uint32(b[12:])
	if uint64(n) > uint64(len(b)-20) {
		return ""
	}
	var doc struct{ Extensions map[string]json.RawMessage }
	if json.Unmarshal(b[20:20+n], &doc) != nil {
		return ""
	}
	var summaries []string
	for _, key := range []string{"VRM", "VRMC_vrm"} {
		var ext struct{ Meta map[string]json.RawMessage }
		if json.Unmarshal(doc.Extensions[key], &ext) != nil {
			continue
		}
		fields := []string{"author", "licenseName", "otherLicenseUrl", "allowedUserName", "commercialUssageName", "otherPermissionUrl", "texture"}
		note := ""
		if key == "VRMC_vrm" {
			fields = []string{"authors", "licenseUrl", "avatarPermission", "commercialUsage", "modification", "allowRedistribution", "otherLicenseUrl", "thumbnailImage"}
			if _, ok := ext.Meta["allowRedistribution"]; !ok {
				note = " allowRedistribution omitted (VRM 1.0 default false). Confirm permission before sharing."
			}
		}
		safe := map[string]any{}
		for _, k := range fields {
			var v any
			if json.Unmarshal(ext.Meta[k], &v) != nil {
				continue
			}
			switch val := v.(type) {
			case string, float64, bool:
				safe[k] = val
			case []any:
				var authors []string
				if k == "authors" && json.Unmarshal(ext.Meta[k], &authors) == nil {
					safe[k] = authors
				}
			}
		}
		raw, _ := json.Marshal(safe)
		summaries = append(summaries, key+" "+string(raw)+note)
	}
	return strings.Join(summaries, " ")
}

// Report produces the same ordered inventory for interactive and JSON callers.
func Report(files []FileCheck, caps *Capabilities, required int64, library bool) (string, error) {
	if len(files) == 0 {
		return "", nil
	}
	slices.SortStableFunc(files, func(a, b FileCheck) int {
		if a.Bytes != b.Bytes {
			return cmp.Compare(b.Bytes, a.Bytes)
		}
		return strings.Compare(a.Path, b.Path)
	})
	limit := int64(FileLimit)
	if caps != nil && caps.MaxFileBytes > 0 {
		limit = min(limit, caps.MaxFileBytes)
	}
	lines := []string{fmt.Sprintf("File limit: %d bytes.", limit)}
	bad, oversize, engine := false, false, false
	for _, f := range files {
		lines = append(lines, f.String())
		bad = bad || f.Problem != nil
		oversize = oversize || f.Bytes > FileLimit
		engine = engine || EngineFormat(f.Path) != ""
	}
	if engine {
		lines = append(lines, "Confirm you have permission to use and distribute these files.")
	}
	if library || slices.ContainsFunc(files, func(f FileCheck) bool { return f.Group == "promotion" }) {
		if caps != nil && caps.ByteQuota > 0 {
			remaining := max(0, caps.ByteQuota-caps.UsedBytes)
			lines = append(lines, fmt.Sprintf("Media library estimate: %d bytes required, %d remaining before reservations. The provider checks availability on upload.", required, remaining))
			if required > remaining {
				bad = true
				lines = append(lines, fmt.Sprintf("Short by %d bytes. Reduce the export or free library space.", required-remaining))
			}
		} else {
			lines = append(lines, fmt.Sprintf("Media library estimate: %d bytes required. Available media library space unknown.", required))
		}
		if library && !oversize && (engine || bad || files[0].Group != "upload") && slices.ContainsFunc(files, func(f FileCheck) bool { return f.Group != "promotion" }) {
			lines = append(lines, GitHubAdvice)
		}
	}
	report := strings.Join(lines, "\n")
	if bad {
		return report, errors.New(report)
	}
	return report, nil
}

func InspectPath(local, name, group string) FileCheck {
	f := FileCheck{Path: name, Group: group}
	if info, err := os.Stat(local); err != nil || !info.Mode().IsRegular() {
		f.Problem = errors.New("missing or unreadable file. Provide a regular file and check permissions")
		return f
	}
	file, err := os.Open(local)
	if err != nil {
		f.Problem = errors.New("cannot open file. Check the path and permissions")
		return f
	}
	defer file.Close()
	f.Inspect(file)
	return f
}

func (f *FileCheck) CheckWrite(c Capabilities, role bool) {
	if f.Problem != nil {
		return
	}
	if err := SizeError(f.Bytes, c.MaxFileBytes); err != nil {
		f.Problem = err
		return
	}
	if ext := EngineFormat(f.Path); ext != "" {
		if role {
			f.Problem = errors.New("engine assets are data. Use the media library instead of a card image slot")
		} else if ext == "data" {
			// Providers advertise Unity writes in formats, independently of engineAssetWrites.
			if !slices.Contains(c.Formats, unityDataMIME) {
				f.Problem = errors.New("unity_data_disabled — Unity .data uploads are not enabled on this provider. Keep the export locally")
			}
		} else if !c.EngineAssetWrites[ext] {
			f.Problem = fmt.Errorf("engine_write_disabled — this provider has not enabled .%s uploads or new signatures. Keep the file locally and try again after support opens", ext)
		}
	}
}

func CheckUploads(paths []string, relative, role string, c Capabilities) (string, error) {
	var files []FileCheck
	var required int64
	engineBatch := slices.ContainsFunc(paths, func(name string) bool { return EngineFormat(name) != "" })
	for _, local := range paths {
		name := filepath.ToSlash(local)
		if filepath.IsAbs(local) {
			name = filepath.Base(local)
		}
		f := InspectPath(local, name, "upload")
		if engineBatch && f.Problem == nil && ContentType(name) == "application/octet-stream" {
			f.Problem = errors.New("unsupported asset format. Export a supported runtime file")
		}
		f.CheckWrite(c, role != "")
		if relative != "" {
			if err := checkLibraryPath(relative); err != nil {
				f.Problem = err
			}
			if (EngineFormat(relative) != "" || EngineFormat(local) != "") && EngineFormat(relative) != EngineFormat(local) {
				f.Problem = errors.New("keep the original engine file extension in --path")
			}
		}
		required += f.Bytes
		files = append(files, f)
	}
	return Report(files, &c, required, role == "")
}
