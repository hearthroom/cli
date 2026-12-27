package game

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/hearthroom/cli/internal/component"
	"github.com/hearthroom/cli/internal/gamecontract"
	"github.com/hearthroom/cli/internal/media"
)

const AssetFile = "assets/manifest.json"
const AssetLimit = media.FileLimit

type Asset struct {
	Path        string `json:"path"`
	Bytes       int64  `json:"bytes"`
	SHA256      string `json:"sha256"`
	Group       string `json:"group"`
	Kind        string `json:"kind"`
	AIGenerated bool   `json:"aiGenerated"`
	URL         string `json:"url,omitempty"`
}

type AssetManifest struct {
	Version int              `json:"version"`
	Assets  map[string]Asset `json:"assets"`
}

func ReadAssets(dir string) (AssetManifest, error) {
	b, err := os.ReadFile(filepath.Join(dir, AssetFile))
	if err != nil {
		return AssetManifest{}, err
	}
	var manifest AssetManifest
	if err := gamecontract.Validate("assets-manifest", b); err != nil {
		return manifest, err
	}
	if err := json.Unmarshal(b, &manifest); err != nil {
		return manifest, err
	}
	return manifest, nil
}

// Manifest walks the asset folder, retaining key names and author metadata for
// files already in the manifest. URLs are filled during push.
func Manifest(dir string) (AssetManifest, error) {
	m, _, err := scanAssets(dir, false, true)
	return m, err
}

// ScanAssets always walks the local directory, even before the first manifest.
// A refresh may update bytes and keys but may not silently remove a dependency.
func ScanAssets(dir string, check bool) (AssetManifest, []media.FileCheck, error) {
	return scanAssets(dir, check, false)
}
func scanAssets(dir string, check, componentChange bool) (AssetManifest, []media.FileCheck, error) {
	existing, err := ReadAssets(dir)
	hasManifest := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return AssetManifest{}, nil, err
	}
	out := AssetManifest{Version: 1, Assets: map[string]Asset{}}
	byPath := map[string]string{}
	for key, a := range existing.Assets {
		if !gamecontract.RelativePath(a.Path) || byPath[a.Path] != "" {
			return out, nil, fmt.Errorf("%s: invalid or duplicate path %q", AssetFile, a.Path)
		}
		byPath[a.Path] = key
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return out, nil, err
	}
	defer root.Close()
	var files []media.FileCheck
	err = fs.WalkDir(root.FS(), "assets", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.HasPrefix(path.Base(name), ".") {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.IsDir() || name == AssetFile {
			return nil
		}
		rel := strings.TrimPrefix(name, "assets/")
		key, tracked := byPath[rel]
		// Installed component guides are local author documentation, not runtime assets.
		if !tracked && strings.HasPrefix(rel, "components/") && strings.EqualFold(path.Ext(rel), ".md") {
			return nil
		}
		old := existing.Assets[key]
		delete(byPath, rel)
		if !tracked {
			key = rel
		}
		a := old
		if a.Group == "" {
			a.Group = "default"
		}
		a.Path, a.Kind, a.URL = rel, assetKind(rel), ""
		f := media.FileCheck{Path: name, Group: a.Group}
		if !gamecontract.RelativePath(name) || !entry.Type().IsRegular() {
			f.Problem = errors.New("use a regular file with a portable relative name")
		} else if file, e := root.Open(name); e != nil {
			f.Problem = e
		} else {
			defer file.Close()
			f.Inspect(file)
		}
		a.Bytes, a.SHA256 = f.Bytes, f.SHA256
		old.URL = ""
		switch {
		case a.Kind == "":
			f.Problem = errors.Join(f.Problem, errors.New("unsupported game asset format. Export a supported runtime file or move the source outside assets/"))
		case out.Assets[key].Path != "":
			f.Problem = fmt.Errorf("duplicate asset key %q. Rename one entry", key)
		case f.Problem == nil && check && hasManifest && (!tracked || a != old):
			f.Problem = errors.New("differs from the manifest. Run hearthroom media manifest")
		}
		files = append(files, f)
		out.Assets[key] = a
		return nil
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return out, files, err
	}
	for rel, key := range byPath {
		if componentChange && strings.HasPrefix(rel, "components/") {
			continue
		}
		a := existing.Assets[key]
		files = append(files, media.FileCheck{Path: "assets/" + rel, Group: a.Group, Problem: fmt.Errorf("missing or ignored file (expected %d bytes). Restore it or remove its obsolete manifest entry", a.Bytes)})
	}
	for _, f := range files {
		if f.Problem != nil {
			_, err := media.Report(files, nil, 0, false)
			return out, files, err
		}
	}
	return out, files, nil
}

func assetKind(name string) string {
	if media.EngineFormat(name) != "" {
		return "data"
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg":
		return "image"
	case ".mp3", ".wav", ".ogg":
		return "audio"
	case ".mp4", ".webm":
		return "video"
	case ".woff", ".woff2":
		return "font"
	case ".js", ".mjs":
		return "script"
	case ".wasm":
		return "wasm"
	case ".pck":
		return "pck"
	case ".json":
		return "json"
	default:
		return ""
	}
}

func SaveAssets(dir string, manifest AssetManifest) error {
	data, err := gamecontract.Encode(manifest)
	if err != nil {
		return err
	}
	if err := gamecontract.Validate("assets-manifest", data); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.MkdirAll("assets", 0o755); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Join(dir, "assets"), ".manifest-")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, err = temp.Write(data)
	if err := errors.Join(err, temp.Chmod(0o644), temp.Close()); err != nil {
		return err
	}
	return root.Rename("assets/"+filepath.Base(temp.Name()), AssetFile)
}

func VerifyGitHub(ctx context.Context, gh component.GitHub, manifest AssetManifest, config component.GitHubHosting) (component.GitHubHosting, error) {
	repo, err := component.Repository(config.Repo, "")
	if err != nil {
		return config, err
	}
	if !gamecontract.RelativePath(config.Root) {
		return config, errors.New("hosting.github.root must be a portable relative path")
	}
	config.Repo = repo
	for _, a := range manifest.Assets {
		full := config.Root + "/" + a.Path
		if len(full) > 1024 || slices.ContainsFunc(strings.Split(full, "/"), func(part string) bool { return len(part) > 255 }) {
			return config, fmt.Errorf("%s is too long. Use at most 1024 bytes total and 255 per segment", full)
		}
		if a.Bytes > AssetLimit || a.Bytes < 0 || assetKind(a.Path) == "" || !gamecontract.RelativePath(a.Path) {
			return config, fmt.Errorf("assets/%s (%d bytes): use a supported relative file within %d bytes", a.Path, a.Bytes, AssetLimit)
		}
	}
	if config.Commit == "" {
		config.Commit, err = gh.ResolveRef(ctx, repo, config.Ref)
		if err != nil {
			return config, fmt.Errorf("resolve hosting ref: %w", err)
		}
	}
	var problems []error
	for _, asset := range manifest.Assets {
		name := config.Root + "/" + asset.Path
		data, err := gh.File(ctx, repo, config.Commit, name, asset.Bytes)
		if err != nil {
			problems = append(problems, fmt.Errorf("%s (%d bytes): %w. Publish the file at the pinned path and check the ref", name, asset.Bytes, err))
			continue
		}
		if int64(len(data)) != asset.Bytes || fmt.Sprintf("%x", sha256.Sum256(data)) != asset.SHA256 {
			problems = append(problems, fmt.Errorf("%s differs from the local file at GitHub commit %s. Publish the matching file (%d bytes)", name, config.Commit, asset.Bytes))
		}
	}
	slices.SortFunc(problems, func(a, b error) int { return strings.Compare(a.Error(), b.Error()) })
	return config, errors.Join(problems...)
}

func CheckAssetManifest(dir string) error {
	_, _, err := ScanAssets(dir, true)
	return err
}
