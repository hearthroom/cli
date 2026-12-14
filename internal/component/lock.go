package component

import (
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

	"github.com/hearthroom/cli/internal/gamecontract"
)

const LockFile = "hearthroom.lock.json"

type LockFileEntry struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

type Locked struct {
	ID             string          `json:"id"`
	Version        string          `json:"version"`
	Source         string          `json:"source"`
	Commit         string          `json:"commit"`
	ManifestSHA256 string          `json:"manifestSha256"`
	Dir            string          `json:"dir"`
	Files          []LockFileEntry `json:"files"`
}

type GitHubHosting struct {
	Repo   string `json:"repo"`
	Ref    string `json:"ref"`
	Root   string `json:"root"`
	Commit string `json:"commit,omitempty"`
}

type Hosting struct {
	Assets string         `json:"assets"`
	GitHub *GitHubHosting `json:"github,omitempty"`
}

type Lock struct {
	Version    int      `json:"lock"`
	Components []Locked `json:"components"`
	Hosting    Hosting  `json:"hosting"`
}

func EmptyLock() Lock {
	return Lock{Version: 1, Components: []Locked{}, Hosting: Hosting{Assets: "library"}}
}

func LoadLock(dir string) (Lock, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return Lock{}, err
	}
	defer root.Close()
	data, err := readLocal(root, LockFile, 512<<10)
	if errors.Is(err, fs.ErrNotExist) {
		return EmptyLock(), nil
	}
	if err != nil {
		return Lock{}, err
	}
	lock, err := DecodeLock(data)
	if err == nil {
		return lock, nil
	}
	if auth := knownLegacyLock(dir); auth != "" {
		if legacy, legacyErr := DecodeExistingLock(data); legacyErr == nil && LockDigest(legacy) == auth {
			return legacy, nil
		}
	}
	return lock, err
}

func DecodeLock(data []byte) (Lock, error) {
	return decodeLock(data, false)
}

// DecodeExistingLock accepts the old gh namespace only for an author lock
// obtained from the provider. It never allows add or update to resolve gh.
func DecodeExistingLock(data []byte) (Lock, error) {
	return decodeLock(data, true)
}

func decodeLock(data []byte, acceptLegacy bool) (Lock, error) {
	var lock Lock
	if len(data) > 512<<10 {
		return lock, fmt.Errorf("component lock exceeds 512 KiB")
	}
	if err := gamecontract.Validate("hearthroom.lock", data); err != nil {
		if !acceptLegacy || !strings.Contains(string(data), `"gh/`) {
			return lock, err
		}
		var legacy Lock
		if err := json.Unmarshal(data, &legacy); err != nil {
			return lock, err
		}
		var object struct {
			Components []map[string]json.RawMessage `json:"components"`
		}
		if err := json.Unmarshal(data, &object); err != nil {
			return lock, err
		}
		for i, item := range legacy.Components {
			if strings.HasPrefix(item.ID, "gh/") {
				object.Components[i]["id"], _ = json.Marshal("legacy-" + item.ID)
				object.Components[i]["dir"], _ = json.Marshal(strings.Replace(item.Dir, "assets/components/gh/", "assets/components/legacy-gh/", 1))
			}
		}
		var fields map[string]json.RawMessage
		_ = json.Unmarshal(data, &fields)
		fields["components"], _ = json.Marshal(object.Components)
		normalized, _ := json.Marshal(fields)
		if err := gamecontract.Validate("hearthroom.lock", normalized); err != nil {
			return lock, err
		}
	}
	if err := json.Unmarshal(data, &lock); err != nil {
		return lock, err
	}
	seen := map[string]bool{}
	for _, item := range lock.Components {
		if seen[item.ID] {
			return lock, fmt.Errorf("duplicate locked component %s", item.ID)
		}
		seen[item.ID] = true
		if item.Dir != path.Join("assets/components", item.ID+"@"+item.Version) {
			return lock, fmt.Errorf("%s: directory %s does not match its identity and version", item.ID, item.Dir)
		}
		repo, err := Repository(item.Source, "")
		if err != nil {
			return lock, err
		}
		if strings.HasPrefix(item.ID, "official/") && repo != "hearthroom/components" ||
			strings.HasPrefix(item.ID, "community/") && repo != "hearthroom/components-community" {
			return lock, fmt.Errorf("%s: repository does not match the curated source", item.ID)
		}
		files := map[string]bool{}
		for _, file := range item.Files {
			canonical := strings.ToLower(file.Path)
			if !gamecontract.RelativePath(file.Path) || files[canonical] {
				return lock, fmt.Errorf("%s: invalid or duplicate path %q", item.ID, file.Path)
			}
			files[canonical] = true
		}
	}
	if gh := lock.Hosting.GitHub; gh != nil && !gamecontract.RelativePath(gh.Root) {
		return lock, fmt.Errorf("hosting.github.root must be a portable relative path")
	}
	return lock, nil
}

func SaveLock(dir string, lock Lock) error {
	data, err := gamecontract.Encode(lock)
	if err != nil {
		return err
	}
	if _, err := DecodeLock(data); err != nil {
		if knownLegacyLock(dir) != LockDigest(lock) {
			return err
		}
		if _, err := DecodeExistingLock(data); err != nil {
			return err
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	return replaceLocal(root, plannedFile{LockFile, data})
}

// VerifyLock checks installed files without contacting a registry or running
// the component's code.
func VerifyLock(dir string, lock Lock) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, item := range lock.Components {
		remaining := int64(FileLimit)
		for _, file := range item.Files {
			name := item.Dir + "/" + file.Path
			data, err := readLocal(root, name, remaining)
			if err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			remaining -= int64(len(data))
			if want := fmt.Sprintf("%x", sha256.Sum256(data)); want != file.SHA256 {
				return fmt.Errorf("%s: SHA-256 differs from %s", name, LockFile)
			}
		}
	}
	return nil
}

func Remove(dir, id string) (Lock, error) {
	lock, err := LoadLock(dir)
	if err != nil {
		return lock, err
	}
	i := slices.IndexFunc(lock.Components, func(item Locked) bool { return item.ID == id })
	if i < 0 {
		return lock, fmt.Errorf("%s is not installed", id)
	}
	remove := lock.Components[i]
	next := lock
	next.Components = slices.Delete(slices.Clone(lock.Components), i, i+1)
	if err := validateDependencies(dir, next, nil, id); err != nil {
		return lock, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return lock, err
	}
	defer root.Close()
	if err := checkRetire(root, remove); err != nil {
		return lock, err
	}
	temp, err := os.MkdirTemp(dir, ".hearthroom-remove-")
	if err != nil {
		return lock, err
	}
	tempName := filepath.Base(temp)
	staged := tempName + "/component"
	if err := root.Rename(remove.Dir, staged); err != nil {
		_ = root.Remove(tempName)
		return lock, err
	}
	if err := SaveLock(dir, next); err != nil {
		if restoreErr := root.Rename(staged, remove.Dir); restoreErr != nil {
			return lock, errors.Join(err, fmt.Errorf("restore component from %s: %w", staged, restoreErr))
		}
		_ = root.Remove(tempName)
		return lock, err
	}
	return next, root.RemoveAll(tempName)
}

func (lock *Lock) Set(entries []Locked) {
	for _, candidate := range entries {
		i := slices.IndexFunc(lock.Components, func(item Locked) bool { return item.ID == candidate.ID })
		if i < 0 {
			lock.Components = append(lock.Components, candidate)
		} else {
			lock.Components[i] = candidate
		}
	}
	sort.Slice(lock.Components, func(i, j int) bool { return lock.Components[i].ID < lock.Components[j].ID })
}

// ReadInstalledManifest reads the verified manifest cached by install and pull.
// Its digest is part of the lock, so local edits cannot change its requirements.
func ReadInstalledManifest(dir string, item Locked) (Manifest, error) {
	var manifest Manifest
	root, err := os.OpenRoot(dir)
	if err != nil {
		return manifest, err
	}
	defer root.Close()
	name := ".hearthroom/component-manifests/" + item.ManifestSHA256 + ".json"
	data, err := readLocal(root, name, IndexLimit)
	if err != nil {
		return manifest, err
	}
	if digest(data) != item.ManifestSHA256 {
		return manifest, fmt.Errorf("cached component manifest differs from the lock")
	}
	if err := validateFetchedComponent(data, item.ID); err != nil {
		return manifest, err
	}
	err = json.Unmarshal(data, &manifest)
	return manifest, err
}

func LockDigest(lock Lock) string {
	raw, _ := json.Marshal(lock)
	return digest(raw)
}

func knownLegacyLock(dir string) string {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return ""
	}
	defer root.Close()
	data, err := readLocal(root, ".hearthroom/state.json", 8<<20)
	if err != nil {
		return ""
	}
	var state struct {
		LegacyGameLockDigest string `json:"legacyGameLockDigest"`
	}
	_ = json.Unmarshal(data, &state)
	return state.LegacyGameLockDigest
}
