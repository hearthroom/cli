package sync

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"

	"github.com/hearthroom/cli/internal/api"
	"github.com/hearthroom/cli/internal/card"
	"github.com/hearthroom/cli/internal/component"
	"github.com/hearthroom/cli/internal/game"
	"github.com/hearthroom/cli/internal/gamecontract"
)

func pullGameAuthoring(ctx context.Context, c *api.Client, f *card.Folder, asset *card.RemoteAsset, result *PullResult) error {
	if asset == nil || !presentJSON(asset.Game) && !presentJSON(asset.ComponentLock) && !presentJSON(asset.Hosting) {
		return nil
	}
	gameData := game.Declaration{}
	var hosting component.Hosting
	var lock component.Lock
	var err error
	if presentJSON(asset.ComponentLock) {
		lock, err = component.DecodeExistingLock(asset.ComponentLock)
		if err != nil {
			return fmt.Errorf("read game lock: %w", err)
		}
	}
	if presentJSON(asset.Hosting) {
		if err := json.Unmarshal(asset.Hosting, &hosting); err != nil {
			return fmt.Errorf("read game hosting: %w", err)
		}
		if hosting.GitHub != nil {
			result.Warnings = append(result.Warnings, fmt.Sprintf("Restore GitHub-hosted game assets from %s at commit %s under %s.",
				hosting.GitHub.Repo, hosting.GitHub.Commit, hosting.GitHub.Root))
		}
	}
	if presentJSON(asset.Game) {
		if err := json.Unmarshal(asset.Game, &gameData); err != nil {
			return fmt.Errorf("read game declaration: %w", err)
		}
	}

	if err := os.MkdirAll(f.Dir, 0o755); err != nil {
		return err
	}
	root, err := os.OpenRoot(f.Dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if f.Manifest.Extra == nil {
		f.Manifest.Extra = make(map[string]any)
	}
	cache := make(map[string]card.Asset)
	var files []pulledGameFile
	for i, address := range gameData.PromoImages {
		data, err := fetchLibraryAsset(ctx, c, address, game.PromoLimit)
		if err != nil {
			return fmt.Errorf("read promotion image %d: %w", i+1, err)
		}
		ext := ""
		for _, candidate := range []string{".png", ".jpg", ".webp"} {
			if component.ImageFormat("image"+candidate, data) {
				ext = candidate
				break
			}
		}
		if ext == "" {
			return fmt.Errorf("promotion image %d is not PNG, JPEG or WebP", i+1)
		}
		sum := fmt.Sprintf("%x", sha256.Sum256(data))
		rel := "promo/" + sum + ext
		files = append(files, pulledGameFile{rel, data})
		cache["game/"+rel] = card.Asset{SHA256: sum, URL: address, StorageScope: "library"}
		gameData.PromoImages[i] = rel
	}

	var assetManifest *game.AssetManifest
	if f.Rules != nil {
		for _, rule := range f.Rules.Rules {
			manifest, found := extractManifest(rule.Replace)
			if !found {
				continue
			}
			assetManifest = &manifest
			break
		}
	}
	if assetManifest != nil {
		restored := map[string]bool{}
		for _, component := range lock.Components {
			for _, item := range component.Files {
				restored[component.Dir+"/"+item.Path] = true
			}
		}
		encoded, err := json.Marshal(assetManifest)
		if err != nil {
			return err
		}
		if err := gamecontract.Validate("assets-manifest", encoded); err != nil {
			return fmt.Errorf("read game bootstrap manifest: %w", err)
		}
		for _, key := range signedFileOrder(*assetManifest) {
			entry := assetManifest.Assets[key]
			rel := "assets/" + entry.Path
			if !gamecontract.RelativePath(rel) || rel == game.AssetFile {
				return fmt.Errorf("invalid game asset path %s", entry.Path)
			}
			if hosting.GitHub == nil && !restored[rel] {
				data, err := fetchLibraryAsset(ctx, c, entry.URL, entry.Bytes)
				if err != nil {
					return fmt.Errorf("read %s: %w", rel, err)
				}
				if int64(len(data)) != entry.Bytes || fmt.Sprintf("%x", sha256.Sum256(data)) != entry.SHA256 {
					return fmt.Errorf("%s: library data differs from the bootstrap manifest", rel)
				}
				files = append(files, pulledGameFile{rel, data})
				cache["game/"+rel] = card.Asset{SHA256: entry.SHA256, URL: entry.URL, StorageScope: "library"}
			}
			entry.URL = ""
			assetManifest.Assets[key] = entry
		}
		data, err := gamecontract.Encode(assetManifest)
		if err != nil {
			return err
		}
		files = append(files, pulledGameFile{game.AssetFile, data})
		f.Rules.Rules, err = injectManifest(f.Rules.Rules, *assetManifest)
		if err != nil {
			return err
		}
	}
	if lock.Version != 0 {
		if old, err := root.ReadFile(component.LockFile); err == nil {
			parsed, err := component.DecodeExistingLock(old)
			if err != nil || card.Digest(parsed) != card.Digest(lock) {
				return fmt.Errorf("local %s conflicts with the stored lock", component.LockFile)
			}
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	for _, file := range files {
		if err := file.check(root); err != nil {
			return err
		}
	}

	var packages []component.Package
	catalog := component.Catalog{Site: c, GitHub: component.GitHub{HTTP: c.HTTP}}
	for _, item := range lock.Components {
		pkg, err := catalog.Restore(ctx, item)
		if err != nil {
			return err
		}
		packages = append(packages, pkg)
	}
	if lock.Version != 0 {
		if err := component.WithLock(f.Dir, func() error {
			if _, checkErr := component.DecodeLock(asset.ComponentLock); checkErr != nil {
				f.State.LegacyGameLockDigest = component.LockDigest(lock)
			}
			return component.RestoreInstall(f.Dir, lock, packages)
		}); err != nil {
			return err
		}
		result.Files = append(result.Files, component.LockFile)
	}
	for _, file := range files {
		wrote, err := file.write(root)
		if err != nil {
			return err
		}
		if wrote {
			result.Downloaded = append(result.Downloaded, file.name)
		}
	}
	if presentJSON(asset.Game) {
		f.Manifest.Extra["game"] = gameData
		f.State.GameContractVersion = max(1, asset.GameContractVersion)
	}
	if presentJSON(asset.Hosting) {
		if hosting.GitHub != nil {
			hosting.GitHub.Commit = ""
		}
		f.Manifest.Extra["hosting"] = hosting
	}
	f.State.GameAssets = cache
	return nil
}

func presentJSON(raw json.RawMessage) bool {
	return len(raw) > 0 && !bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

func fetchLibraryAsset(ctx context.Context, c *api.Client, address string, limit int64) ([]byte, error) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return nil, errors.New("expected an HTTPS library URL from the provider")
	}
	body, _, err := c.Download(ctx, address)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("asset exceeds %d bytes", limit)
	}
	return data, nil
}

type pulledGameFile struct {
	name string
	data []byte
}

func (f pulledGameFile) check(root *os.Root) error {
	info, err := root.Lstat(f.name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() != int64(len(f.data)) {
		return fmt.Errorf("local %s conflicts with the stored game asset", f.name)
	}
	data, err := root.ReadFile(f.name)
	if err != nil {
		return err
	}
	if !bytes.Equal(data, f.data) {
		return fmt.Errorf("local %s conflicts with the stored game asset", f.name)
	}
	return nil
}

func (f pulledGameFile) write(root *os.Root) (bool, error) {
	if err := f.check(root); err != nil {
		return false, err
	}
	if _, err := root.Lstat(f.name); err == nil {
		return false, nil
	}
	if err := root.MkdirAll(path.Dir(f.name), 0o755); err != nil {
		return false, err
	}
	target, err := root.OpenFile(f.name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return false, err
	}
	_, writeErr := target.Write(f.data)
	if err := errors.Join(writeErr, target.Close()); err != nil {
		_ = root.Remove(f.name)
		return false, fmt.Errorf("write %s: %w", filepath.FromSlash(f.name), err)
	}
	return true, nil
}
