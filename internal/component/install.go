package component

import (
	"bytes"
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
	"sort"
	"strings"

	"github.com/Masterminds/semver/v3"
	"github.com/gofrs/flock"

	"github.com/hearthroom/cli/internal/gamecontract"
)

type Package struct {
	Lock        Locked
	Manifest    Manifest
	RawManifest []byte
	Files       map[string][]byte
}

func (c Catalog) fetch(ctx context.Context, entry CatalogEntry) (Package, error) {
	out := Package{Files: make(map[string][]byte)}
	if !gamecontract.RelativePath(entry.Directory) || !commitPattern.MatchString(entry.Commit) {
		return out, fmt.Errorf("%s: published pin has no valid directory and commit", entry.ID)
	}
	repo, err := Repository(entry.Source, "")
	if err != nil {
		return out, err
	}
	namespace, _, _ := strings.Cut(entry.ID, "/")
	wantRepo := map[string]string{"official": "hearthroom/components", "community": "hearthroom/components-community"}[namespace]
	if wantRepo != "" && repo != wantRepo {
		return out, fmt.Errorf("%s: published repository %s does not match %s", entry.ID, repo, wantRepo)
	}
	raw, err := c.GitHub.File(ctx, repo, entry.Commit, entry.Directory+"/"+ComponentFile, IndexLimit)
	if err != nil {
		return out, err
	}
	sum := fmt.Sprintf("%x", sha256.Sum256(raw))
	if sum != entry.ManifestSHA256 {
		return out, fmt.Errorf("%s: component manifest SHA-256 does not match the published pin", entry.ID)
	}
	if err := validateFetchedComponent(raw, entry.ID); err != nil {
		return out, fmt.Errorf("%s: %w", entry.ID, err)
	}
	if err := json.Unmarshal(raw, &out.Manifest); err != nil {
		return out, err
	}
	if out.Manifest.ID != entry.ID || out.Manifest.Version != entry.Version ||
		entry.Rating != "" && out.Manifest.Rating != entry.Rating ||
		entry.License != "" && out.Manifest.License != "" && out.Manifest.License != entry.License {
		return out, fmt.Errorf("%s: component identity, version, rating or license differs from the catalog", entry.ID)
	}
	out.RawManifest = raw
	out.Lock = Locked{
		ID: entry.ID, Version: entry.Version, Source: "github:" + repo, Commit: entry.Commit,
		ManifestSHA256: sum, Dir: path.Join("assets/components", entry.ID+"@"+entry.Version),
		Files: []LockFileEntry{},
	}
	used := int64(0)
	paths := map[string]bool{}
	for _, file := range out.Manifest.Files {
		canonical := strings.ToLower(file.Path)
		if !gamecontract.RelativePath(file.Path) || paths[canonical] || file.Bytes > FileLimit-used {
			return out, fmt.Errorf("%s: invalid path, duplicate file or component size exceeded for %s", entry.ID, file.Path)
		}
		paths[canonical] = true
		data, err := c.GitHub.File(ctx, repo, entry.Commit, entry.Directory+"/"+file.Path, file.Bytes)
		if err != nil {
			return out, err
		}
		if int64(len(data)) != file.Bytes || fmt.Sprintf("%x", sha256.Sum256(data)) != file.SHA256 {
			return out, fmt.Errorf("%s: size or SHA-256 differs for %s", entry.ID, file.Path)
		}
		used += file.Bytes
		out.Lock.Files = append(out.Lock.Files, LockFileEntry{Path: file.Path, SHA256: file.SHA256})
		out.Files[file.Path] = data
	}
	return out, nil
}

func existingItem(lock Lock, id string) *Locked {
	for i := range lock.Components {
		if lock.Components[i].ID == id {
			return &lock.Components[i]
		}
	}
	return nil
}

type Installer struct {
	Catalog
	waiting map[string]bool
	loaded  map[string]Package
	named   map[string]bool // asked for in this command
	update  bool
	lock    Lock
}

// Plan works out the lock and the packages that add or update refs. A card holds
// one copy of a component that both curated sources publish: a dependency on
// either is met by the copy the card has, and naming the other one replaces it.
func (c Catalog) Plan(ctx context.Context, lock Lock, refs []string, update bool) (Lock, []Package, error) {
	p := &Installer{Catalog: c, waiting: map[string]bool{}, loaded: map[string]Package{}, named: map[string]bool{}, update: update}
	p.lock = lock
	p.lock.Components = slices.Clone(lock.Components)
	for _, ref := range refs {
		id, _, err := ParseReference(ref)
		if err != nil {
			return lock, nil, err
		}
		other := counterpart(id)
		if p.named[other] && !update {
			return lock, nil, fmt.Errorf("%s and %s are the same component; a card holds one of them, so name only one", other, id)
		}
		p.named[id] = true
		if !update {
			p.lock.Components = slices.DeleteFunc(p.lock.Components, func(item Locked) bool { return item.ID == other })
		} else if existingItem(lock, id) == nil {
			return lock, nil, fmt.Errorf("%s is not installed; use component add", id)
		}
	}
	for _, ref := range refs {
		id, exact, _ := ParseReference(ref)
		if err := p.resolve(ctx, id, exact, nil, nil); err != nil {
			return lock, nil, err
		}
	}
	entries := make([]Locked, 0, len(p.loaded))
	packages := make([]Package, 0, len(p.loaded))
	for _, item := range p.loaded {
		entries = append(entries, item.Lock)
		packages = append(packages, item)
	}
	slices.SortFunc(packages, func(a, b Package) int { return strings.Compare(a.Lock.ID, b.Lock.ID) })
	p.lock.Set(entries)
	return p.lock, packages, nil
}

// counterpart returns the ID of the same component in the other curated source,
// or "". The two sources share one version line: the official source only
// publishes files that the community source released under the same version.
func counterpart(id string) string {
	switch source, name, _ := strings.Cut(id, "/"); source {
	case "official":
		return "community/" + name
	case "community":
		return "official/" + name
	}
	return ""
}

// installedAs finds id in the lock, or the copy from the other curated source.
func installedAs(lock Lock, id string) *Locked {
	if item := existingItem(lock, id); item != nil {
		return item
	}
	if other := counterpart(id); other != "" {
		return existingItem(lock, other)
	}
	return nil
}

// inCard returns the ID under which this card has, or is about to have, the
// component a dependency asks for.
func (p *Installer) inCard(id string) string {
	other := counterpart(id)
	if other == "" || p.named[id] {
		return id
	}
	if _, loaded := p.loaded[id]; loaded || existingItem(p.lock, id) != nil && !p.named[other] {
		return id
	}
	if _, loaded := p.loaded[other]; loaded || p.named[other] || existingItem(p.lock, other) != nil {
		return other
	}
	return id
}

func (p *Installer) resolve(ctx context.Context, id, exact string, constraints *semver.Constraints, parent *Locked) error {
	wanted := id
	if parent != nil {
		id = p.inCard(id)
	}
	if p.waiting[id] {
		return fmt.Errorf("component dependency cycle at %s", id)
	}
	if picked, ok := p.loaded[id]; ok {
		version, _ := semver.StrictNewVersion(picked.Lock.Version)
		if exact != "" && picked.Lock.Version != exact || constraints != nil && !constraints.Check(version) {
			return fmt.Errorf("conflicting version requirements for %s (%s selected)", id, picked.Lock.Version)
		}
		return nil
	}
	p.waiting[id] = true
	defer delete(p.waiting, id)

	old := existingItem(p.lock, id)
	if parent != nil && !Curated(id) {
		parentSource, _, _ := strings.Cut(parent.ID, "/")
		namespace, _, _ := strings.Cut(id, "/")
		if Curated(parent.ID) {
			return fmt.Errorf("%s depends on %s outside the curated catalog", parent.ID, id)
		}
		if namespace != parentSource {
			if old != nil {
				if version, err := semver.StrictNewVersion(old.Version); err == nil && constraints.Check(version) {
					return nil
				}
			}
			return fmt.Errorf("%s requires %s (%s); use component add explicitly for that source first", parent.ID, id, constraints)
		}
	}
	pinned := exact
	if pinned == "" && parent != nil && old != nil && !(p.update && p.named[id]) {
		if v, err := semver.StrictNewVersion(old.Version); err == nil && constraints.Check(v) {
			pinned = old.Version
		}
	}
	var item CatalogDetail
	var err error
	if Curated(id) {
		item, err = p.Lookup(ctx, id, pinned, constraints)
	} else {
		item, err = p.LookupPersonal(ctx, id, pinned, constraints, old)
	}
	if err != nil {
		if id != wanted && errors.Is(err, errNoMatchingVersion) {
			return fmt.Errorf("%s needs %s %s, and %w. To use the one from the other source instead, run \"hearthroom component add %s\" first", parent.ID, wanted, constraints, err, wanted)
		}
		return err
	}
	if old != nil && !strings.EqualFold(item.Source, old.Source) {
		return fmt.Errorf("%s now points to %s; the lock records %s", id, item.Source, old.Source)
	}
	if old != nil && old.Version == item.Version && (old.Commit != item.Commit || old.ManifestSHA256 != item.ManifestSHA256) {
		return fmt.Errorf("%s@%s changed since it was locked; install a new version", id, item.Version)
	}
	pkg, err := p.fetch(ctx, item.CatalogEntry)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(pkg.Manifest.Requires.Components))
	for name := range pkg.Manifest.Requires.Components {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		rule, err := semver.NewConstraint(pkg.Manifest.Requires.Components[name])
		if err != nil {
			return fmt.Errorf("%s: invalid version range for %s: %w", id, name, err)
		}
		if err := p.resolve(ctx, name, "", rule, &pkg.Lock); err != nil {
			return err
		}
	}
	p.loaded[id] = pkg
	return nil
}

// WithLock serializes CLI operations that change the component lock or its
// files inside one card folder.
func WithLock(dir string, fn func() error) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.MkdirAll(".hearthroom", 0o700); err != nil {
		return err
	}
	st, err := root.Lstat(".hearthroom")
	if err != nil || !st.IsDir() {
		return fmt.Errorf("component operations require a local .hearthroom directory")
	}
	lock := flock.New(filepath.Join(dir, ".hearthroom", "component-operation.lock"))
	if err := lock.Lock(); err != nil {
		return err
	}
	defer lock.Close()
	return fn()
}

// Install validates the lock and every planned file before writing. Existing
// package directories are verified in place and local edits stop the install.
func Install(dir string, lock Lock, packages []Package) error {
	return installPackages(dir, lock, packages, false, false, true)
}

func RestoreInstall(dir string, lock Lock, packages []Package) error {
	return installPackages(dir, lock, packages, false, true, true)
}

func InstallWithTemplates(dir string, lock Lock, packages []Package, templates bool) error {
	return installPackages(dir, lock, packages, templates, false, true)
}

func InstallWithOptions(dir string, lock Lock, packages []Package, templates, updateAssets bool) error {
	return installPackages(dir, lock, packages, templates, false, updateAssets)
}

func installPackages(dir string, lock Lock, packages []Package, templates, existing, updateAssets bool) error {
	raw, err := gamecontract.Encode(lock)
	if err != nil {
		return err
	}
	if _, err := decodeLock(raw, existing); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()

	var edits []localEdit
	if templates {
		edits, err = planTemplates(root, packages)
		if err != nil {
			return err
		}
	}
	for _, pkg := range packages {
		if len(pkg.RawManifest) != 0 {
			if digest(pkg.RawManifest) != pkg.Lock.ManifestSHA256 {
				return fmt.Errorf("%s: installed manifest differs from the lock", pkg.Lock.ID)
			}
			name := path.Join(".hearthroom/component-manifests", pkg.Lock.ManifestSHA256+".json")
			edits = append(edits, localEdit{name: name, after: pkg.RawManifest})
		}
	}
	if err := validateDependencies(dir, lock, packages, ""); err != nil {
		return err
	}
	previous, err := LoadLock(dir)
	if err != nil {
		return err
	}
	retired, versionEdits, err := planVersionChange(root, previous, lock, packages, updateAssets)
	if err != nil {
		return err
	}
	edits = append(edits, versionEdits...)
	need := make([]Package, 0, len(packages))
	for _, pkg := range packages {
		item := existingItem(lock, pkg.Lock.ID)
		if item == nil || item.Dir != pkg.Lock.Dir || !slices.Equal(item.Files, pkg.Lock.Files) || len(pkg.Files) != len(item.Files) {
			return fmt.Errorf("%s: package files do not match the lock", pkg.Lock.ID)
		}
		for _, file := range item.Files {
			data, ok := pkg.Files[file.Path]
			if !ok || fmt.Sprintf("%x", sha256.Sum256(data)) != file.SHA256 {
				return fmt.Errorf("%s: package file %s does not match the lock", pkg.Lock.ID, file.Path)
			}
		}
		if _, err := root.Lstat(item.Dir); errors.Is(err, fs.ErrNotExist) {
			need = append(need, pkg)
		} else if err != nil {
			return err
		} else if err := VerifyLock(dir, Lock{Components: []Locked{*item}}); err != nil {
			return err
		}
	}

	stagePath, err := os.MkdirTemp(dir, ".hearthroom-component-")
	if err != nil {
		return err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(stagePath)
		}
	}()
	stage := filepath.Base(stagePath)
	for i, pkg := range need {
		for _, file := range pkg.Lock.Files {
			loc := path.Join(stage, fmt.Sprint(i), file.Path)
			if err := root.MkdirAll(path.Dir(loc), 0o755); err != nil {
				return err
			}
			if err := root.WriteFile(loc, pkg.Files[file.Path], 0o644); err != nil {
				return err
			}
		}
	}

	var committed []string
	retiredPaths := map[string]string{}
	saved := false
	var written []localEdit
	defer func() {
		if !saved {
			for _, edit := range slices.Backward(written) {
				if edit.before == nil {
					_ = root.Remove(edit.name)
				} else {
					_ = replaceLocal(root, plannedFile{edit.name, edit.before})
				}
			}
			for previous, saved := range retiredPaths {
				if err := root.Rename(saved, previous); err != nil {
					cleanup = false
				}
			}
			for _, destination := range committed {
				_ = root.RemoveAll(destination)
			}
		}
	}()
	for i, pkg := range need {
		destination := pkg.Lock.Dir
		if err := root.MkdirAll(path.Dir(destination), 0o755); err != nil {
			return err
		}
		if _, err := root.Lstat(destination); !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("refusing to replace an existing component directory %s", destination)
		}
		if err := root.Rename(path.Join(stage, fmt.Sprint(i)), destination); err != nil {
			return err
		}
		committed = append(committed, destination)
	}
	for i, retire := range retired {
		staged := path.Join(stage, fmt.Sprintf("retired-%d", i))
		if err := root.Rename(retire.Dir, staged); err != nil {
			return err
		}
		retiredPaths[retire.Dir] = staged
	}
	for _, edit := range edits {
		current, err := readLocal(root, edit.name, FileLimit)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if edit.before == nil && current != nil && strings.HasPrefix(edit.name, ".hearthroom/component-manifests/") {
			if digest(current) != digest(edit.after) {
				return fmt.Errorf("%s has unexpected local changes", edit.name)
			}
			continue
		}
		if !bytes.Equal(edit.before, current) {
			return fmt.Errorf("%s was modified during installation", edit.name)
		}
		if err := root.MkdirAll(path.Dir(edit.name), 0o755); err != nil {
			return err
		}
		if err := replaceLocal(root, plannedFile{edit.name, edit.after}); err != nil {
			return err
		}
		written = append(written, edit)
	}
	if err := replaceLocal(root, plannedFile{LockFile, raw}); err != nil {
		return err
	}
	saved = true
	return nil
}

// Restore retrieves the exact package named in a lock. It independently checks
// the source at the recorded commit, then compares every restored hash.
func (c Catalog) Restore(ctx context.Context, item Locked) (Package, error) {
	data, err := c.GitHub.File(ctx, item.Source, item.Commit, SourceFile, IndexLimit)
	if err != nil {
		return Package{}, err
	}
	if !strings.HasPrefix(item.ID, "gh/") {
		if err := gamecontract.Validate("hearthroom-source", data); err != nil {
			return Package{}, err
		}
	}
	var source Source
	if err := json.Unmarshal(data, &source); err != nil {
		return Package{}, err
	}
	namespace, name, _ := strings.Cut(item.ID, "/")
	if source.Name != namespace {
		return Package{}, fmt.Errorf("%s: recorded commit belongs to source %s", item.ID, source.Name)
	}
	preferred := "components/" + name
	slices.SortStableFunc(source.Components, func(a, b string) int {
		switch {
		case a == preferred && b != preferred:
			return -1
		case b == preferred && a != preferred:
			return 1
		default:
			return 0
		}
	})
	for _, dir := range source.Components {
		raw, err := c.GitHub.File(ctx, item.Source, item.Commit, dir+"/"+ComponentFile, IndexLimit)
		if err != nil {
			return Package{}, err
		}
		if fmt.Sprintf("%x", sha256.Sum256(raw)) != item.ManifestSHA256 {
			continue
		}
		pkg, err := c.fetch(ctx, CatalogEntry{ID: item.ID, Version: item.Version, Source: item.Source,
			Commit: item.Commit, Directory: dir, ManifestSHA256: item.ManifestSHA256})
		if err != nil {
			return Package{}, err
		}
		want := slices.Clone(item.Files)
		got := slices.Clone(pkg.Lock.Files)
		sortFiles := func(a, b LockFileEntry) int { return strings.Compare(a.Path, b.Path) }
		slices.SortFunc(want, sortFiles)
		slices.SortFunc(got, sortFiles)
		if !slices.Equal(got, want) {
			return Package{}, fmt.Errorf("%s: the pinned manifest's files differ from the lock", item.ID)
		}
		pkg.Lock = item
		return pkg, nil
	}
	return Package{}, fmt.Errorf("%s: no source manifest at %s matches the lock", item.ID, item.Commit)
}

// validateFetchedComponent checks a manifest fetched for installation. When
// the manifest is refused and its kind is one this build does not know, a
// newer contract has probably added it, so the user is asked to upgrade.
func validateFetchedComponent(raw []byte, id string) error {
	err := validateComponentManifest(raw, id)
	if err == nil {
		return nil
	}
	var head struct {
		Kind json.RawMessage `json:"kind"`
	}
	var kind string
	if json.Unmarshal(raw, &head) == nil && json.Unmarshal(head.Kind, &kind) == nil && kind != "" && !gamecontract.KnownComponentKind(kind) {
		return fmt.Errorf("component kind %q is not known to this build; if a newer contract added it, run `hearthroom upgrade` and try again: %w", kind, err)
	}
	return err
}

func validateComponentManifest(raw []byte, id string) error {
	err := gamecontract.Validate("component", raw)
	if err == nil || !strings.HasPrefix(id, "gh/") {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return fmt.Errorf("invalid legacy component manifest")
	}
	var actual string
	if json.Unmarshal(fields["id"], &actual) != nil || actual != id {
		return err
	}
	fields["id"], _ = json.Marshal("legacy-" + id)
	normalized, _ := json.Marshal(fields)
	return gamecontract.Validate("component", normalized)
}
