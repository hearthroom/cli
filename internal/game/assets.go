package game

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/hearthroom/cli/internal/component"
	"github.com/hearthroom/cli/internal/gamecontract"
)

const AssetFile = "assets/manifest.json"
const AssetLimit = 100 << 20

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
	existing, err := ReadAssets(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return AssetManifest{}, err
	}
	out := AssetManifest{Version: 1, Assets: map[string]Asset{}}
	type named struct {
		key   string
		asset Asset
	}
	byPath := map[string]named{}
	for key, asset := range existing.Assets {
		if !gamecontract.RelativePath(asset.Path) {
			return out, fmt.Errorf("%s: invalid path %q", AssetFile, asset.Path)
		}
		if _, ok := byPath[asset.Path]; ok {
			return out, fmt.Errorf("%s: duplicate path %q", AssetFile, asset.Path)
		}
		byPath[asset.Path] = named{key, asset}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return out, err
	}
	defer root.Close()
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
		if name == AssetFile || entry.IsDir() {
			return nil
		}
		rel := strings.TrimPrefix(name, "assets/")
		kind := assetKind(rel)
		if kind == "" {
			if _, tracked := byPath[rel]; tracked {
				return fmt.Errorf("%s uses an unsupported game asset format", name)
			}
			return nil
		}
		size, digest, err := hashAsset(root, name, entry)
		if err != nil {
			return err
		}
		key := rel
		var asset Asset
		if old, ok := byPath[rel]; ok {
			key, asset = old.key, old.asset
		}
		if asset.Group == "" {
			asset.Group = "default"
		}
		if _, taken := out.Assets[key]; taken {
			return fmt.Errorf("%s: duplicate asset key %q", AssetFile, key)
		}
		asset.Path, asset.Kind, asset.Bytes, asset.SHA256, asset.URL = rel, kind, size, digest, ""
		out.Assets[key] = asset
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) && len(existing.Assets) == 0 {
		err = nil
	}
	return out, err
}

func hashAsset(root *os.Root, name string, entry fs.DirEntry) (int64, string, error) {
	if !gamecontract.RelativePath(name) || !entry.Type().IsRegular() {
		return 0, "", fmt.Errorf("%s must be a regular file with a portable name", name)
	}
	f, err := root.Open(name)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, io.LimitReader(f, AssetLimit+1))
	if err != nil {
		return 0, "", err
	}
	if size > AssetLimit {
		return 0, "", fmt.Errorf("%s exceeds 100 MiB", name)
	}
	return size, fmt.Sprintf("%x", hash.Sum(nil)), nil
}

func assetKind(name string) string {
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
	if config.Commit == "" {
		config.Commit, err = gh.ResolveRef(ctx, repo, config.Ref)
		if err != nil {
			return config, fmt.Errorf("resolve hosting ref: %w", err)
		}
	}
	for _, asset := range manifest.Assets {
		name := config.Root + "/" + asset.Path
		data, err := gh.File(ctx, repo, config.Commit, name, asset.Bytes)
		if err != nil {
			return config, err
		}
		if int64(len(data)) != asset.Bytes || fmt.Sprintf("%x", sha256.Sum256(data)) != asset.SHA256 {
			return config, fmt.Errorf("%s differs from the local file at GitHub commit %s", name, config.Commit)
		}
	}
	return config, nil
}

func CheckAssetManifest(dir string) error {
	stored, err := ReadAssets(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	actual, err := Manifest(dir)
	if err != nil {
		return err
	}
	if len(stored.Assets) != len(actual.Assets) {
		return errors.New("asset files differ from the manifest; run hearthroom media manifest")
	}
	for key, known := range stored.Assets {
		known.URL = ""
		if actual.Assets[key] != known {
			return fmt.Errorf("%s differs from the manifest; run hearthroom media manifest", known.Path)
		}
	}
	return nil
}
