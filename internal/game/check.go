// Package game checks locally authored Hearthroom game cards and prepares
// their game metadata for the author-asset API.
package game

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/hearthroom/cli/internal/card"
	"github.com/hearthroom/cli/internal/check"
	"github.com/hearthroom/cli/internal/component"
	"github.com/hearthroom/cli/internal/gamecontract"
	"github.com/hearthroom/cli/internal/media"
	"github.com/hearthroom/cli/internal/preset"
)

const PromoLimit = 2 << 20

//go:embed game-tags.json
var tagsJSON []byte

type Declaration struct {
	Engine      string   `json:"engine"`
	Tags        []int    `json:"tags"`
	PromoImages []string `json:"promoImages,omitempty"`
}

type Finding struct {
	Path    string `json:"path"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (f Finding) Error() string { return fmt.Sprintf("%s [%s]: %s", f.Path, f.Code, f.Message) }

type Authoring struct {
	Manifest   AssetManifest
	Inventory  []media.FileCheck
	References []media.FileCheck
	Promos     []media.FileCheck
	// DeclarationOnly keeps non-sandbox submissions independent of the sandbox bundle.
	DeclarationOnly bool
	Game            *Declaration
	ClearGame       bool
	ContractVersion int
	Hosting         *component.Hosting
	Lock            component.Lock
	HasLock         bool
}

var knownTags = func() map[int]bool {
	var list struct {
		Tags []struct {
			ID int `json:"id"`
		} `json:"tags"`
	}
	if err := json.Unmarshal(tagsJSON, &list); err != nil {
		panic(err)
	}
	tags := make(map[int]bool, len(list.Tags))
	for _, tag := range list.Tags {
		tags[tag.ID] = true
	}
	return tags
}()

// Check applies the game checks shared by the CLI preflight and card push.
// requireGame is set by the explicit game check command.
func Check(folder *card.Folder, requireGame bool) (Authoring, []Finding) {
	var meta Authoring
	findings := []Finding{}
	add := func(path, code, message string) {
		findings = append(findings, Finding{path, code, message})
	}
	localGame, hasGame := folder.Manifest.Extra["game"]
	_, hasHosting := folder.Manifest.Extra["hosting"]
	_, lockErr := os.Lstat(filepath.Join(folder.Dir, component.LockFile))
	meta.HasLock = !errors.Is(lockErr, os.ErrNotExist)
	if requireGame && (!hasGame || localGame == nil) {
		add("card.json/game", "GAME_REQUIRED", "Declare the game engine and game tags.")
	}
	if !hasGame && !hasHosting && !meta.HasLock {
		return meta, findings
	}
	meta.ClearGame = hasGame && localGame == nil
	var legacy bool
	fields := map[string]any{}
	for _, key := range []string{"game", "hosting"} {
		if value, ok := folder.Manifest.Extra[key]; ok {
			if key == "game" && value == nil {
				continue
			}
			fields[key] = value
		}
	}
	if declaration, ok := fields["game"].(map[string]any); ok {
		// Old folders may have reviewer instructions. Ignore only this retired
		// field without editing the author's copy or hiding other schema errors.
		clone := maps.Clone(declaration)
		delete(clone, "howToPlay")
		if _, hasTags := clone["tags"]; !hasTags && folder.State.GameContractVersion == 1 {
			legacy = true
			clone["tags"] = []int{19}
		}
		fields["game"] = clone
	}
	raw, err := json.Marshal(fields)
	if err == nil {
		err = gamecontract.Validate("card", raw)
	}
	if err != nil {
		add("card.json", "GAME_SCHEMA", err.Error())
		return meta, findings
	}
	var document struct {
		Game    *Declaration       `json:"game"`
		Hosting *component.Hosting `json:"hosting"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		add("card.json", "GAME_SCHEMA", err.Error())
		return meta, findings
	}
	meta.Game, meta.Hosting = document.Game, document.Hosting
	if meta.Game != nil {
		if legacy {
			meta.Game.Tags = nil
			meta.ContractVersion = 1
		} else {
			meta.ContractVersion = 2
		}
	}
	if meta.Game != nil {
		checkDeclaration(folder.Dir, &meta, add)
	}
	if requireGame {
		checkContextPresets(folder, add)
	}
	if hasGame && (folder.Rules == nil || folder.Rules.PageMode != "sandbox") {
		meta.DeclarationOnly = true
		meta.HasLock = false
		meta.Hosting = nil
		return meta, findings
	}
	meta.Lock, err = component.LoadLock(folder.Dir)
	if err == nil && meta.HasLock {
		err = component.VerifyLock(folder.Dir, meta.Lock)
	}
	if err != nil {
		add(component.LockFile, "COMPONENT_LOCK_INVALID", err.Error())
	}
	if requireGame && err == nil {
		for _, item := range meta.Lock.Components {
			manifest, err := component.ReadInstalledManifest(folder.Dir, item)
			if err != nil {
				add(item.Dir, "COMPONENT_REQUIREMENTS_UNAVAILABLE", "Could not verify the cached component manifest. Run hearthroom component restore (or pass --source-dir for a local component repository).")
				continue
			}
			facts := check.ContractFacts()
			if !slices.Contains(facts.SupportedProtocols, manifest.Requires.Protocol) {
				add(item.Dir, "COMPONENT_PROTOCOL", fmt.Sprintf("Requires sandbox protocol %d. This build lists %v.", manifest.Requires.Protocol, facts.SupportedProtocols))
			}
			for _, capability := range manifest.Requires.Capabilities {
				prefix := map[string]string{"contexts": "context.", "cardTools": "message.", "saves": "save.", "archive": "archive.", "shared": "shared.", "rooms": "room."}[capability]
				found := slices.ContainsFunc(facts.SDK.Capabilities, func(value string) bool { return strings.HasPrefix(value, prefix) })
				if !found || prefix == "" {
					add(item.Dir, "COMPONENT_CAPABILITY", fmt.Sprintf("The sandbox does not declare %s.", capability))
				}
			}
		}
	}
	if requireGame {
		meta.Manifest, meta.Inventory, err = ScanAssets(folder.Dir, true)
		if err == nil {
			err = meta.CheckReferences(folder)
		}
		if err != nil {
			add(AssetFile, "GAME_ASSET_MANIFEST", err.Error())
		} else {
			findings = append(findings, checkScripts(folder, meta.Manifest, meta.Hosting != nil && meta.Hosting.Assets == "github")...)
		}
	}
	if meta.Hosting != nil && meta.Hosting.GitHub != nil && !gamecontract.RelativePath(meta.Hosting.GitHub.Root) {
		add("card.json/hosting/github/root", "HOSTING_ROOT", "Use a portable repository-relative directory.")
	}
	return meta, findings
}

// checkContextPresets reports presets the platform would refuse on push, which
// answers only that the preset is invalid.
func checkContextPresets(folder *card.Folder, add func(string, string, string)) {
	for _, raw := range folder.Contexts {
		var declaration struct {
			ID     string          `json:"id"`
			Preset json.RawMessage `json:"preset"`
		}
		if json.Unmarshal(raw, &declaration) != nil {
			continue // card.Load reports it
		}
		if _, err := preset.CheckDocument(declaration.Preset); err != nil {
			add(contextPresetFile(folder.Dir, declaration.ID), "CONTEXT_PRESET", err.Error())
		}
	}
}

// contextPresetFile names the preset file a context refers to; the loaded
// declaration already holds the file's content.
func contextPresetFile(dir, id string) string {
	file := card.ContextsDir + "/" + id + ".json"
	var source struct {
		Preset string `json:"preset"`
	}
	raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(file)))
	if err != nil || json.Unmarshal(raw, &source) != nil || source.Preset == "" {
		return file
	}
	return source.Preset
}

func checkDeclaration(dir string, meta *Authoring, add func(string, string, string)) {
	declaration := meta.Game
	for i, id := range declaration.Tags {
		if !knownTags[id] {
			add(fmt.Sprintf("card.json/game/tags/%d", i), "GAME_TAG_UNKNOWN", fmt.Sprintf("Tag ID %d is not in the pinned game tag list.", id))
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		add("card.json/game/promoImages", "GAME_IMAGE_UNREADABLE", err.Error())
		return
	}
	defer root.Close()
	for _, file := range declaration.PromoImages {
		item := media.FileCheck{Path: file, Group: "promotion"}
		if err := checkPromo(root, file, &item); err != nil {
			add(file, "GAME_IMAGE_INVALID", err.Error())
		} else {
			meta.Promos = append(meta.Promos, item)
		}
	}
}

func checkPromo(root *os.Root, path string, item *media.FileCheck) error {
	if !gamecontract.RelativePath(path) {
		return fmt.Errorf("use a path relative to the card folder")
	}
	info, err := root.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > PromoLimit {
		return fmt.Errorf("use a regular image file no larger than 2 MiB")
	}
	f, err := root.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	header := make([]byte, 12)
	n, err := io.ReadFull(f, header)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return err
	}
	if !component.ImageFormat(path, header[:n]) {
		return fmt.Errorf("use a PNG, JPEG or WebP image whose format matches the extension")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	item.Inspect(f)
	return item.Problem
}
