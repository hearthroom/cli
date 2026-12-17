package component

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"slices"
	"strings"

	"github.com/hearthroom/cli/internal/gamecontract"
)

// RestoreOptions control where locked manifests and files can be read from.
type RestoreOptions struct {
	SourceDir string
	Offline   bool
}

// RestoreResult summarizes what RestoreAll hydrated from pinned sources.
type RestoreResult struct {
	Components         int `json:"components"`
	RestoredComponents int `json:"restoredComponents"`
	RestoredManifests  int `json:"restoredManifests"`
}

// EnsureManifestCaches populates missing .hearthroom/component-manifests/<sha256>.json
// entries for every locked component, verifying each manifest's SHA-256 and file list
// against the lock before writing. Already-cached valid manifests make no network calls.
func (c Catalog) EnsureManifestCaches(ctx context.Context, dir string, lock Lock, opts RestoreOptions) (int, error) {
	if len(lock.Components) == 0 {
		return 0, nil
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return 0, err
	}
	defer root.Close()

	hydrated := 0
	for _, item := range lock.Components {
		if _, err := ReadInstalledManifest(dir, item); err == nil {
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return hydrated, fmt.Errorf("%s: %w", item.ID, err)
		}
		raw, err := c.fetchManifestForLock(ctx, item, opts)
		if err != nil {
			return hydrated, err
		}
		if _, err := validateRestoredManifest(raw, item); err != nil {
			return hydrated, err
		}
		if err := ensureHearthroomManifestDir(root); err != nil {
			return hydrated, err
		}
		name := path.Join(".hearthroom/component-manifests", item.ManifestSHA256+".json")
		if err := replaceLocal(root, plannedFile{name, raw}); err != nil {
			return hydrated, err
		}
		hydrated++
	}
	return hydrated, nil
}

// RestoreAll restores any missing locked component directories, missing files inside
// existing component directories, and missing cached component manifests without
// overwriting locally modified files.
func (c Catalog) RestoreAll(ctx context.Context, dir string, lock Lock, opts RestoreOptions) (RestoreResult, error) {
	res := RestoreResult{Components: len(lock.Components)}
	if len(lock.Components) == 0 {
		return res, nil
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return res, err
	}
	defer root.Close()

	type partialRestore struct {
		item    Locked
		pkg     Package
		missing []LockFileEntry
	}

	var missingPkgs []Package
	var partials []partialRestore
	missingManifestForPkg := 0
	for _, item := range lock.Components {
		_, statErr := root.Lstat(item.Dir)
		if errors.Is(statErr, fs.ErrNotExist) {
			if _, merr := ReadInstalledManifest(dir, item); errors.Is(merr, fs.ErrNotExist) {
				missingManifestForPkg++
			}
			pkg, err := c.restorePackage(ctx, item, opts)
			if err != nil {
				return res, err
			}
			missingPkgs = append(missingPkgs, pkg)
			continue
		}
		if statErr != nil {
			return res, statErr
		}
		missingFiles, err := inspectInstalledComponent(root, item)
		if err != nil {
			return res, err
		}
		if len(missingFiles) > 0 {
			pkg, err := c.restorePackage(ctx, item, opts)
			if err != nil {
				return res, err
			}
			partials = append(partials, partialRestore{item: item, pkg: pkg, missing: missingFiles})
		}
	}

	if len(missingPkgs) > 0 {
		if err := RestoreInstall(dir, lock, missingPkgs); err != nil {
			return res, err
		}
		res.RestoredComponents += len(missingPkgs)
		res.RestoredManifests += missingManifestForPkg
	}

	for _, partial := range partials {
		if err := writeMissingComponentFiles(root, partial.item, partial.pkg, partial.missing); err != nil {
			return res, err
		}
		if len(partial.pkg.RawManifest) > 0 {
			if _, merr := ReadInstalledManifest(dir, partial.item); errors.Is(merr, fs.ErrNotExist) {
				if err := ensureHearthroomManifestDir(root); err != nil {
					return res, err
				}
				name := path.Join(".hearthroom/component-manifests", partial.item.ManifestSHA256+".json")
				if err := replaceLocal(root, plannedFile{name, partial.pkg.RawManifest}); err != nil {
					return res, err
				}
				res.RestoredManifests++
			}
		}
		if err := VerifyLock(dir, Lock{Components: []Locked{partial.item}}); err != nil {
			return res, err
		}
		res.RestoredComponents++
	}

	hydrated, err := c.EnsureManifestCaches(ctx, dir, lock, opts)
	if err != nil {
		return res, err
	}
	res.RestoredManifests += hydrated
	return res, nil
}

// inspectInstalledComponent verifies every present locked file in an existing
// component directory and returns locked files that are missing on disk.
func inspectInstalledComponent(root *os.Root, item Locked) ([]LockFileEntry, error) {
	if !gamecontract.RelativePath(item.Dir) {
		return nil, fmt.Errorf("%q is not a portable relative path", item.Dir)
	}
	for i, ch := range item.Dir {
		if ch == '/' {
			stat, err := root.Lstat(item.Dir[:i])
			if err != nil {
				return nil, fmt.Errorf("%s: %w", item.Dir[:i], err)
			}
			if !stat.IsDir() {
				return nil, fmt.Errorf("%s must be a regular directory", item.Dir[:i])
			}
		}
	}
	stat, err := root.Lstat(item.Dir)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", item.Dir, err)
	}
	if !stat.IsDir() {
		return nil, fmt.Errorf("%s must be a regular directory", item.Dir)
	}

	remaining := int64(FileLimit)
	var missing []LockFileEntry
	for _, file := range item.Files {
		name := item.Dir + "/" + file.Path
		data, err := readLocal(root, name, remaining)
		if errors.Is(err, fs.ErrNotExist) {
			missing = append(missing, file)
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		remaining -= int64(len(data))
		if digest(data) != file.SHA256 {
			return nil, fmt.Errorf("%s: SHA-256 differs from %s", name, LockFile)
		}
	}
	return missing, nil
}

func writeMissingComponentFiles(root *os.Root, item Locked, pkg Package, missing []LockFileEntry) error {
	var created []string
	rollback := func() {
		for _, name := range slices.Backward(created) {
			_ = root.Remove(name)
		}
	}
	for _, file := range missing {
		data, ok := pkg.Files[file.Path]
		if !ok || digest(data) != file.SHA256 {
			rollback()
			return fmt.Errorf("%s: restored package missing verified file %s", item.ID, file.Path)
		}
		name := item.Dir + "/" + file.Path
		if !gamecontract.RelativePath(name) {
			rollback()
			return fmt.Errorf("%q is not a portable relative path", name)
		}
		if err := root.MkdirAll(path.Dir(name), 0o755); err != nil {
			rollback()
			return err
		}
		f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			rollback()
			return fmt.Errorf("restore %s: %w", name, err)
		}
		_, writeErr := f.Write(data)
		if err := errors.Join(writeErr, f.Close()); err != nil {
			_ = root.Remove(name)
			rollback()
			return fmt.Errorf("restore %s: %w", name, err)
		}
		created = append(created, name)
	}
	return nil
}

func ensureHearthroomManifestDir(root *os.Root) error {
	if _, err := root.Lstat(".hearthroom"); errors.Is(err, fs.ErrNotExist) {
		if err := root.MkdirAll(".hearthroom", 0o700); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	return root.MkdirAll(".hearthroom/component-manifests", 0o755)
}

func validateRestoredManifest(raw []byte, item Locked) (Manifest, error) {
	if digest(raw) != item.ManifestSHA256 {
		return Manifest{}, fmt.Errorf("%s: manifest SHA-256 does not match the lock", item.ID)
	}
	if err := validateFetchedComponent(raw, item.ID); err != nil {
		return Manifest{}, fmt.Errorf("%s: %w", item.ID, err)
	}
	var manifest Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return Manifest{}, err
	}
	if manifest.ID != item.ID || manifest.Version != item.Version {
		return Manifest{}, fmt.Errorf("%s: manifest identity or version differs from the lock", item.ID)
	}
	want := slices.Clone(item.Files)
	got := make([]LockFileEntry, 0, len(manifest.Files))
	for _, f := range manifest.Files {
		got = append(got, LockFileEntry{Path: f.Path, SHA256: f.SHA256})
	}
	sortFiles := func(a, b LockFileEntry) int { return strings.Compare(a.Path, b.Path) }
	slices.SortFunc(want, sortFiles)
	slices.SortFunc(got, sortFiles)
	if !slices.Equal(got, want) {
		return Manifest{}, fmt.Errorf("%s: the pinned manifest's files differ from the lock", item.ID)
	}
	return manifest, nil
}

func (c Catalog) fetchManifestForLock(ctx context.Context, item Locked, opts RestoreOptions) ([]byte, error) {
	var localErr error
	if opts.SourceDir != "" {
		if raw, _, err := readLocalLockedManifest(ctx, opts.SourceDir, item); err == nil {
			return raw, nil
		} else {
			localErr = err
		}
	}
	if opts.Offline {
		if localErr != nil {
			return nil, fmt.Errorf("%s: %w", item.ID, localErr)
		}
		return nil, fmt.Errorf("%s: offline mode cannot fetch cached manifest without --source-dir", item.ID)
	}
	raw, ghErr := c.fetchManifestFromGitHub(ctx, item)
	if ghErr == nil {
		return raw, nil
	}
	if localErr != nil {
		return nil, fmt.Errorf("%s: local source (%v) and remote fetch (%w)", item.ID, localErr, ghErr)
	}
	return nil, ghErr
}

func (c Catalog) fetchManifestFromGitHub(ctx context.Context, item Locked) ([]byte, error) {
	namespace, name, _ := strings.Cut(item.ID, "/")
	preferred := "components/" + name
	// Fast path: standard layout components/<name>/component.json avoids an extra
	// hearthroom-source.json request when the SHA-256 matches the lock.
	if raw, err := c.GitHub.File(ctx, item.Source, item.Commit, preferred+"/"+ComponentFile, IndexLimit); err == nil {
		if digest(raw) == item.ManifestSHA256 {
			return raw, nil
		}
	}

	data, err := c.GitHub.File(ctx, item.Source, item.Commit, SourceFile, IndexLimit)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(item.ID, "gh/") {
		if err := gamecontract.Validate("hearthroom-source", data); err != nil {
			return nil, err
		}
	}
	var source Source
	if err := json.Unmarshal(data, &source); err != nil {
		return nil, err
	}
	if source.Name != namespace {
		return nil, fmt.Errorf("%s: recorded commit belongs to source %s", item.ID, source.Name)
	}
	for _, dir := range source.Components {
		if dir == preferred {
			continue
		}
		raw, err := c.GitHub.File(ctx, item.Source, item.Commit, dir+"/"+ComponentFile, IndexLimit)
		if err != nil {
			return nil, err
		}
		if digest(raw) == item.ManifestSHA256 {
			return raw, nil
		}
	}
	return nil, fmt.Errorf("%s: no source manifest at %s matches the lock", item.ID, item.Commit)
}

func readLocalLockedManifest(ctx context.Context, sourceDir string, item Locked) ([]byte, string, error) {
	_, name, _ := strings.Cut(item.ID, "/")
	preferred := "components/" + name

	tryWorktree := func(dir string) ([]byte, bool) {
		rel, ok := safeJoinedRelative(dir, ComponentFile)
		if !ok {
			return nil, false
		}
		raw, err := readBoundedLocal(sourceDir, rel, IndexLimit)
		if err == nil && digest(raw) == item.ManifestSHA256 {
			return raw, true
		}
		return nil, false
	}

	if raw, ok := tryWorktree(preferred); ok {
		return raw, preferred, nil
	}
	if srcBytes, err := readBoundedLocal(sourceDir, SourceFile, IndexLimit); err == nil {
		var source Source
		if json.Unmarshal(srcBytes, &source) == nil {
			for _, dir := range source.Components {
				if dir == preferred {
					continue
				}
				if raw, ok := tryWorktree(dir); ok {
					return raw, dir, nil
				}
			}
		}
	}

	if commitPattern.MatchString(item.Commit) {
		tryGit := func(dir string) ([]byte, bool) {
			rel, ok := safeJoinedRelative(dir, ComponentFile)
			if !ok {
				return nil, false
			}
			raw, err := gitShowFile(ctx, sourceDir, item.Commit, rel, IndexLimit)
			if err == nil && digest(raw) == item.ManifestSHA256 {
				return raw, true
			}
			return nil, false
		}
		if raw, ok := tryGit(preferred); ok {
			return raw, preferred, nil
		}
		if srcBytes, err := gitShowFile(ctx, sourceDir, item.Commit, SourceFile, IndexLimit); err == nil {
			var source Source
			if json.Unmarshal(srcBytes, &source) == nil {
				for _, dir := range source.Components {
					if dir == preferred {
						continue
					}
					if raw, ok := tryGit(dir); ok {
						return raw, dir, nil
					}
				}
			}
		}
	}
	return nil, "", fmt.Errorf("no manifest matching %s in %s", item.ManifestSHA256[:min(12, len(item.ManifestSHA256))], sourceDir)
}

func (c Catalog) restorePackage(ctx context.Context, item Locked, opts RestoreOptions) (Package, error) {
	var localErr error
	if opts.SourceDir != "" {
		if pkg, err := restorePackageFromLocal(ctx, opts.SourceDir, item); err == nil {
			return pkg, nil
		} else {
			localErr = err
		}
	}
	if opts.Offline {
		if localErr != nil {
			return Package{}, fmt.Errorf("%s: %w", item.ID, localErr)
		}
		return Package{}, fmt.Errorf("%s: offline mode cannot restore component without --source-dir", item.ID)
	}
	pkg, err := c.Restore(ctx, item)
	if err != nil && localErr != nil {
		return Package{}, fmt.Errorf("%s: local source (%v) and remote fetch (%w)", item.ID, localErr, err)
	}
	return pkg, err
}

func restorePackageFromLocal(ctx context.Context, sourceDir string, item Locked) (Package, error) {
	raw, compDir, err := readLocalLockedManifest(ctx, sourceDir, item)
	if err != nil {
		return Package{}, err
	}
	manifest, err := validateRestoredManifest(raw, item)
	if err != nil {
		return Package{}, err
	}
	pkg := Package{
		Lock:        item,
		Manifest:    manifest,
		RawManifest: raw,
		Files:       make(map[string][]byte, len(manifest.Files)),
	}
	used := int64(0)
	for _, f := range manifest.Files {
		if f.Bytes > FileLimit-used {
			return Package{}, fmt.Errorf("%s: component size exceeded", item.ID)
		}
		rel, ok := safeJoinedRelative(compDir, f.Path)
		if !ok {
			return Package{}, fmt.Errorf("%s: invalid file path %q", item.ID, f.Path)
		}
		var data []byte
		if wt, err := readBoundedLocal(sourceDir, rel, f.Bytes); err == nil && int64(len(wt)) == f.Bytes && digest(wt) == f.SHA256 {
			data = wt
		} else if commitPattern.MatchString(item.Commit) {
			if gt, gerr := gitShowFile(ctx, sourceDir, item.Commit, rel, f.Bytes); gerr == nil && int64(len(gt)) == f.Bytes && digest(gt) == f.SHA256 {
				data = gt
			}
		}
		if data == nil {
			return Package{}, fmt.Errorf("%s: local source missing %s matching lock SHA-256", item.ID, f.Path)
		}
		used += f.Bytes
		pkg.Files[f.Path] = data
	}
	return pkg, nil
}

func gitShowFile(ctx context.Context, repoDir, commit, rel string, max int64) ([]byte, error) {
	if !commitPattern.MatchString(commit) || !gamecontract.RelativePath(rel) {
		return nil, fmt.Errorf("invalid git ref or path")
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(runCtx, "git", "-C", repoDir, "show", commit+":"+rel)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	data, readErr := io.ReadAll(io.LimitReader(stdout, max+1))
	if int64(len(data)) > max {
		cancel()
		_ = stdout.Close()
		_ = cmd.Wait()
		return nil, fmt.Errorf("git file %s exceeds %d bytes", rel, max)
	}
	waitErr := cmd.Wait()
	if readErr != nil {
		return nil, readErr
	}
	if waitErr != nil {
		return nil, fmt.Errorf("git show %s:%s: %s", commit[:8], rel, strings.TrimSpace(stderr.String()))
	}
	return data, nil
}
