package component

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/Masterminds/semver/v3"

	"github.com/hearthroom/cli/internal/gamecontract"
)

func validateDependencies(dir string, next Lock, packages []Package, removed string) error {
	installed := map[string]Manifest{}
	for _, pkg := range packages {
		if pkg.Manifest.ID != "" {
			installed[pkg.Lock.ID] = pkg.Manifest
		}
	}
	for _, entry := range next.Components {
		manifest, ok := installed[entry.ID]
		if !ok {
			var err error
			manifest, err = ReadInstalledManifest(dir, entry)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return fmt.Errorf("%s: %w", entry.ID, err)
			}
		}
		for id, rangeText := range manifest.Requires.Components {
			dependency := installedAs(next, id)
			if dependency == nil {
				if id == removed || removed != "" && counterpart(id) == removed {
					return fmt.Errorf("cannot remove %s because %s requires it", removed, entry.ID)
				}
				return fmt.Errorf("%s requires %s (%s)", entry.ID, id, rangeText)
			}
			rule, err := semver.NewConstraint(rangeText)
			if err != nil {
				return err
			}
			version, err := semver.StrictNewVersion(dependency.Version)
			if err != nil || !rule.Check(version) {
				return fmt.Errorf("%s requires %s (%s), but the lock would pin %s", entry.ID, id, rangeText, dependency.Version)
			}
		}
	}
	return nil
}

// CheckSaveFormat reports components whose new version stores saves in another
// format than the version it replaces. Players of a published card keep their
// saves, so this is the author's decision.
func CheckSaveFormat(dir string, old Lock, packages []Package) error {
	var changes []string
	for _, pkg := range packages {
		previous := installedAs(old, pkg.Lock.ID)
		if previous == nil || previous.ManifestSHA256 == pkg.Lock.ManifestSHA256 {
			continue
		}
		manifest, err := ReadInstalledManifest(dir, *previous)
		if err != nil {
			return fmt.Errorf("%s: %w", previous.ID, err)
		}
		if manifest.SaveVersion != pkg.Manifest.SaveVersion {
			changes = append(changes, fmt.Sprintf("%s@%s → %s@%s (save format %d → %d)",
				previous.ID, previous.Version, pkg.Lock.ID, pkg.Lock.Version, manifest.SaveVersion, pkg.Manifest.SaveVersion))
		}
	}
	if len(changes) == 0 {
		return nil
	}
	return fmt.Errorf("this changes the save format:\n  %s\nPlayers of the published card may lose their progress, and going back later may not bring it back. Nothing was changed. Read the component's notes on old saves, then run the command again with --accept-save-format", strings.Join(changes, "\n  "))
}

func checkRetire(root *os.Root, item Locked) error {
	if err := VerifyLock(root.Name(), Lock{Components: []Locked{item}}); err != nil {
		return err
	}
	tracked := map[string]bool{}
	for _, entry := range item.Files {
		tracked[item.Dir+"/"+entry.Path] = true
	}
	return fs.WalkDir(root.FS(), item.Dir, func(name string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && !tracked[name] {
			return fmt.Errorf("move the untracked file %s before changing %s", name, item.ID)
		}
		return err
	})
}

// planVersionChange keeps the keys in a saved asset manifest stable. Game
// scripts refer to keys, and the new component may live in a different dir.
func planVersionChange(root *os.Root, old, next Lock, packages []Package, updateAssets bool) ([]Locked, []localEdit, error) {
	var retired []Locked
	moved := map[string]string{}
	updated := map[string]Package{}
	for _, pkg := range packages {
		updated[pkg.Lock.ID] = pkg
	}
	for _, previous := range old.Components {
		current := installedAs(next, previous.ID)
		if current == nil || current.Dir == previous.Dir {
			continue
		}
		if err := checkRetire(root, previous); err != nil {
			return nil, nil, err
		}
		retired = append(retired, previous)
		for _, file := range previous.Files {
			moved[previous.Dir+"/"+file.Path] = current.Dir + "/" + file.Path
		}
	}
	if len(moved) == 0 {
		return retired, nil, nil
	}
	var edits []localEdit
	if updateAssets {
		const assets = "assets/manifest.json"
		manifest, err := readLocal(root, assets, FileLimit)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, nil, err
		}
		if manifest != nil {
			var fields struct {
				Version int                       `json:"version"`
				Assets  map[string]map[string]any `json:"assets"`
			}
			if err := json.Unmarshal(manifest, &fields); err != nil {
				return nil, nil, err
			}
			for key, metadata := range fields.Assets {
				name, _ := metadata["path"].(string)
				nextPath, ok := moved["assets/"+name]
				if !ok {
					continue
				}
				for _, pkg := range updated {
					fileName, ok := strings.CutPrefix(nextPath, pkg.Lock.Dir+"/")
					if !ok {
						continue
					}
					data, exists := pkg.Files[fileName]
					if !exists {
						return nil, nil, fmt.Errorf("the new %s no longer provides %s; update the game asset manifest first", pkg.Lock.ID, key)
					}
					metadata["path"] = strings.TrimPrefix(nextPath, "assets/")
					metadata["sha256"] = digest(data)
					metadata["bytes"] = len(data)
					delete(metadata, "url")
					break
				}
			}
			nextJSON, err := gamecontract.Encode(fields)
			if err != nil {
				return nil, nil, err
			}
			if err := gamecontract.Validate("assets-manifest", nextJSON); err != nil {
				return nil, nil, err
			}
			edits = append(edits, localEdit{assets, manifest, nextJSON})
		}
	}
	const rulesFile = "rules.json"
	rules, err := readLocal(root, rulesFile, FileLimit)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, err
	}
	if rules != nil {
		replacement := string(rules)
		for old, current := range moved {
			replacement = strings.ReplaceAll(replacement, old, current)
		}
		if replacement != string(rules) {
			if !json.Valid([]byte(replacement)) {
				return nil, nil, fmt.Errorf("%s could not be updated to use the new component paths", rulesFile)
			}
			edits = append(edits, localEdit{rulesFile, rules, []byte(replacement)})
		}
	}
	return retired, edits, nil
}
