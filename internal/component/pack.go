package component

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/Masterminds/semver/v3"

	"github.com/hearthroom/cli/internal/gamecontract"
)

type PackResult struct {
	Components int      `json:"components"`
	Updated    []string `json:"updated"`
	JoinURL    string   `json:"joinUrl,omitempty"`
}

type plannedFile struct {
	name string
	data []byte
}

// Pack refreshes the file digests and the index. Check validates the same plan
// without modifying the source. Target applies the curated submission rules.
func Pack(dir string, check bool, target string) (PackResult, error) {
	result := PackResult{Updated: []string{}}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return result, err
	}
	defer root.Close()

	var source Source
	if err := readManifest(root, SourceFile, "hearthroom-source", &source); err != nil {
		return result, err
	}
	if target == "" && (source.Name == "official" || source.Name == "community") {
		target = source.Name
	}
	if target != "" {
		if source.Name != target || source.Owner != "hearthroom" {
			return result, fmt.Errorf("%s must identify the %s source owned by hearthroom", SourceFile, target)
		}
		if err := checkLicense(target, source.License); err != nil {
			return result, fmt.Errorf("%s: %w", SourceFile, err)
		}
	}

	index := Index{Protocol: source.Protocol, Components: []IndexEntry{}}
	seen := map[string]bool{}
	var changes []plannedFile
	for _, componentDir := range source.Components {
		name := path.Join(componentDir, ComponentFile)
		if !gamecontract.RelativePath(componentDir) {
			return result, fmt.Errorf("%s: invalid component directory %q", SourceFile, componentDir)
		}
		original, updated, entry, err := packComponent(root, source, componentDir, target)
		if err != nil {
			return result, fmt.Errorf("%s: %w", name, err)
		}
		if seen[entry.ID] {
			return result, fmt.Errorf("%s: duplicate component %s", SourceFile, entry.ID)
		}
		seen[entry.ID] = true
		index.Components = append(index.Components, entry)
		if !equivalentJSON(original, updated) {
			changes = append(changes, plannedFile{name, updated})
		}
	}
	sort.Slice(index.Components, func(i, j int) bool { return index.Components[i].ID < index.Components[j].ID })
	indexJSON, err := gamecontract.Encode(index)
	if err != nil {
		return result, err
	}
	if len(indexJSON) > IndexLimit {
		return result, fmt.Errorf("%s exceeds %d bytes", IndexFile, IndexLimit)
	}
	if err := gamecontract.Validate("hearthroom-index", indexJSON); err != nil {
		return result, fmt.Errorf("%s: %w", IndexFile, err)
	}
	current, err := readLocal(root, IndexFile, IndexLimit)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return result, err
	}
	if !equivalentJSON(current, indexJSON) {
		changes = append(changes, plannedFile{IndexFile, indexJSON})
	}
	result.Components = len(index.Components)
	for _, change := range changes {
		result.Updated = append(result.Updated, change.name)
	}
	if check {
		if len(changes) != 0 {
			return result, fmt.Errorf("stale component metadata: %s; run hearthroom component pack", strings.Join(result.Updated, ", "))
		}
		return result, nil
	}
	for _, change := range changes {
		if err := replaceLocal(root, change); err != nil {
			return result, fmt.Errorf("%s: %w", change.name, err)
		}
	}
	return result, nil
}

func readManifest(root *os.Root, name, schema string, target any) error {
	data, err := readLocal(root, name, IndexLimit)
	if err == nil {
		err = gamecontract.Validate(schema, data)
	}
	if err == nil {
		err = json.Unmarshal(data, target)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

func loadIndex(dir string) (Index, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return Index{}, err
	}
	defer root.Close()
	var index Index
	err = readManifest(root, IndexFile, "hearthroom-index", &index)
	return index, err
}

func packComponent(root *os.Root, source Source, dir, target string) ([]byte, []byte, IndexEntry, error) {
	original, err := readLocal(root, path.Join(dir, ComponentFile), IndexLimit)
	if err != nil {
		return nil, nil, IndexEntry{}, err
	}
	var fields map[string]json.RawMessage
	var manifest Manifest
	if err := json.Unmarshal(original, &fields); err != nil || fields == nil {
		return nil, nil, IndexEntry{}, errors.New("component manifest must be a JSON object")
	}
	if err := json.Unmarshal(original, &manifest); err != nil {
		return nil, nil, IndexEntry{}, err
	}
	namespace, _, _ := strings.Cut(manifest.ID, "/")
	if namespace != source.Name {
		return nil, nil, IndexEntry{}, fmt.Errorf("component %s must use the %s source name", manifest.ID, source.Name)
	}
	license := manifest.License
	if license == "" {
		license = source.License
	}
	if err := checkLicense(target, license); err != nil {
		return nil, nil, IndexEntry{}, err
	}

	for name, constraint := range manifest.Requires.Components {
		if target != "" && !Curated(name) {
			return nil, nil, IndexEntry{}, fmt.Errorf("curated dependency %s must be in the platform catalog", name)
		}
		if _, err := semver.NewConstraint(constraint); err != nil {
			return nil, nil, IndexEntry{}, fmt.Errorf("invalid dependency range for %s: %w", name, err)
		}
	}
	files, err := packagePaths(root, dir, manifest)
	if err != nil {
		return nil, nil, IndexEntry{}, err
	}
	var total int64
	for i := range files {
		file := &files[i]
		if file.License != "" && target != "" {
			if err := checkLicense(target, file.License); err != nil {
				return nil, nil, IndexEntry{}, fmt.Errorf("%s: %w", file.Path, err)
			}
		}
		data, err := readLocal(root, dir+"/"+file.Path, FileLimit-total)
		if err != nil {
			return nil, nil, IndexEntry{}, fmt.Errorf("%s: %w", file.Path, err)
		}
		if file.Path == manifest.Entry && len(data) > 2<<20 {
			return nil, nil, IndexEntry{}, fmt.Errorf("%s: the entry exceeds the 2 MiB startup budget", file.Path)
		}
		if target != "" {
			if err := checkCuratedFile(file.Path, data); err != nil {
				return nil, nil, IndexEntry{}, err
			}
		}
		file.Bytes = int64(len(data))
		total += file.Bytes
		file.SHA256 = fmt.Sprintf("%x", sha256.Sum256(data))
	}
	for _, image := range append([]string{manifest.Cover}, manifest.Screenshots...) {
		data, err := readLocal(root, dir+"/"+image, IndexLimit)
		if err != nil {
			return nil, nil, IndexEntry{}, fmt.Errorf("image %q: %w", image, err)
		}
		if !ImageFormat(image, data) {
			return nil, nil, IndexEntry{}, fmt.Errorf("%s must be a PNG, JPEG or WebP image", image)
		}
	}
	if _, err := readLocal(root, dir+"/"+manifest.AgentGuide, 64<<10); err != nil {
		return nil, nil, IndexEntry{}, fmt.Errorf("agentGuide: %w", err)
	}

	filesJSON, err := json.Marshal(files)
	if err != nil {
		return nil, nil, IndexEntry{}, err
	}
	var priorFiles []File
	_ = json.Unmarshal(fields["files"], &priorFiles)
	updated := original
	if !slices.Equal(priorFiles, files) {
		fields["files"] = filesJSON
		updated, err = gamecontract.Encode(fields)
		if err != nil {
			return nil, nil, IndexEntry{}, err
		}
	}
	if err := gamecontract.Validate("component", updated); err != nil {
		return nil, nil, IndexEntry{}, err
	}
	entry := manifest.IndexEntry
	entry.Dir, entry.License = dir, license
	return original, updated, entry, nil
}

func packagePaths(root *os.Root, dir string, manifest Manifest) ([]File, error) {
	files := map[string]File{}
	for _, file := range manifest.Files {
		if _, found := files[file.Path]; found {
			return nil, fmt.Errorf("duplicate package path %q", file.Path)
		}
		files[file.Path] = file
	}
	paths := append([]string{manifest.Entry, manifest.Provides.Variables}, manifest.Provides.Contexts...)
	paths = append(paths, manifest.Provides.Tools...)
	for _, name := range paths {
		if _, ok := files[name]; name != "" && !ok {
			files[name] = File{Path: name}
		}
	}
	for _, folder := range []string{"dist", "assets"} {
		err := fs.WalkDir(root.FS(), dir+"/"+folder, func(name string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				return nil
			}
			base := strings.ToLower(path.Base(name))
			if strings.HasSuffix(base, ".md") || strings.Contains(base, "license") || strings.HasPrefix(base, ".") {
				return nil
			}
			name = strings.TrimPrefix(name, dir+"/")
			if _, ok := files[name]; !ok {
				files[name] = File{Path: name}
			}
			return nil
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	for _, contextFile := range manifest.Provides.Contexts {
		companion := strings.TrimSuffix(contextFile, ".json") + ".preset.json"
		if _, ok := files[companion]; ok {
			continue
		}
		if info, err := root.Lstat(dir + "/" + companion); err == nil && info.Mode().IsRegular() {
			files[companion] = File{Path: companion}
		}
	}
	result := make([]File, 0, len(files))
	portable := map[string]bool{}
	for name, file := range files {
		key := strings.ToLower(name)
		if !gamecontract.RelativePath(name) || portable[key] {
			return nil, fmt.Errorf("invalid or duplicate portable file path %q", name)
		}
		portable[key] = true
		result = append(result, file)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Path < result[j].Path })
	return result, nil
}

// spdxLicenses is the SPDX license list, version 3.0.23 of spdx-license-ids
// (CC0-1.0), the same list the site checks sources against.
//
//go:embed spdx.txt
var spdxText string
var spdxLicenses = strings.Fields(spdxText)

func checkLicense(target, license string) error {
	if license == "" || strings.TrimSpace(license) != license || strings.ContainsAny(license, "\r\n") {
		return fmt.Errorf("invalid license %q", license)
	}
	switch target {
	case "official":
		if license == "MIT" {
			return nil
		}
	case "community":
		if slices.Contains([]string{"MIT", "Apache-2.0", "BSD-2-Clause", "BSD-3-Clause"}, license) {
			return nil
		}
	case "":
		if slices.Contains(spdxLicenses, license) {
			return nil
		}
		return fmt.Errorf("license %q is not an SPDX license ID; see https://spdx.org/licenses/", license)
	default:
		return fmt.Errorf("unknown submission target %q", target)
	}
	return fmt.Errorf("license %q is not allowed in the %s source", license, target)
}

func ImageFormat(name string, data []byte) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".png":
		return bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n"))
	case ".jpg", ".jpeg":
		return bytes.HasPrefix(data, []byte("\xff\xd8\xff"))
	case ".webp":
		return len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP"))
	default:
		return false
	}
}

func replaceLocal(root *os.Root, change plannedFile) error {
	dir := filepath.Join(root.Name(), filepath.FromSlash(path.Dir(change.name)))
	temp, err := os.CreateTemp(dir, ".hearthroom-pack-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if err := temp.Chmod(0o644); err != nil {
		temp.Close()
		return err
	}
	_, writeErr := temp.Write(change.data)
	if err := temp.Close(); err != nil {
		return errors.Join(writeErr, err)
	}
	if writeErr != nil {
		return writeErr
	}
	return root.Rename(path.Join(path.Dir(change.name), filepath.Base(temp.Name())), change.name)
}
