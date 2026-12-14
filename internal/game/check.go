// Package game checks locally authored Hearthroom game cards and prepares
// their game metadata for the author-asset API.
package game

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/hearthroom/cli/internal/card"
	"github.com/hearthroom/cli/internal/check"
	"github.com/hearthroom/cli/internal/component"
	"github.com/hearthroom/cli/internal/gamecontract"
)

const PromoLimit = 2 << 20

//go:embed game-tags.json
var tagsJSON []byte

type Declaration struct {
	Engine      string   `json:"engine"`
	HowToPlay   string   `json:"howToPlay"`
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
		add("card.json/game", "GAME_REQUIRED", "Declare the game engine, play instructions and game tags.")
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
	if declaration, ok := fields["game"].(map[string]any); ok && folder.State.GameContractVersion == 1 {
		if _, hasTags := declaration["tags"]; !hasTags {
			legacy = true
			clone := make(map[string]any, len(declaration)+1)
			for k, v := range declaration {
				clone[k] = v
			}
			clone["tags"] = []int{19}
			fields["game"] = clone
		}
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
				add(item.Dir, "COMPONENT_REQUIREMENTS_UNAVAILABLE", "Could not verify the cached component manifest. Restore this component at its locked version.")
				continue
			}
			facts := check.ContractFacts()
			if !slices.Contains(facts.SupportedProtocols, manifest.Requires.Protocol) {
				add(item.Dir, "COMPONENT_PROTOCOL", fmt.Sprintf("Requires sandbox protocol %d. This build lists %v.", manifest.Requires.Protocol, facts.SupportedProtocols))
			}
			for _, capability := range manifest.Requires.Capabilities {
				prefix := map[string]string{"contexts": "context.", "cardTools": "message.", "saves": "save.", "archive": "archive.", "shared": "shared."}[capability]
				found := slices.ContainsFunc(facts.SDK.Capabilities, func(value string) bool { return strings.HasPrefix(value, prefix) })
				if !found || prefix == "" {
					add(item.Dir, "COMPONENT_CAPABILITY", fmt.Sprintf("The sandbox does not declare %s.", capability))
				}
			}
		}
	}
	if requireGame {
		if err := CheckAssetManifest(folder.Dir); err != nil {
			add(AssetFile, "GAME_ASSET_MANIFEST", err.Error())
		} else {
			findings = append(findings, checkScripts(folder, meta.Hosting != nil && meta.Hosting.Assets == "github")...)
		}
	}
	if meta.Hosting != nil && meta.Hosting.GitHub != nil && !gamecontract.RelativePath(meta.Hosting.GitHub.Root) {
		add("card.json/hosting/github/root", "HOSTING_ROOT", "Use a portable repository-relative directory.")
	}
	if meta.Game == nil {
		return meta, findings
	}

	if folder.Rules == nil || folder.Rules.PageMode != "sandbox" {
		add("rules.json/pageMode", "GAME_REQUIRES_SANDBOX", "Set the page mode to sandbox.")
	}
	noTools := len(folder.Manifest.Tools) == 0 || bytes.Equal(bytes.TrimSpace(folder.Manifest.Tools), []byte("[]")) ||
		bytes.Equal(bytes.TrimSpace(folder.Manifest.Tools), []byte("null"))
	if len(meta.Lock.Components) == 0 && len(folder.Contexts) == 0 &&
		(folder.Variables == nil || folder.Variables.Empty) && noTools {
		add("card.json/game", "GAME_CAPABILITY_REQUIRED", "Add a locked component, card tool, context or card variable.")
	}
	for i, id := range meta.Game.Tags {
		if !knownTags[id] {
			add(fmt.Sprintf("card.json/game/tags/%d", i), "GAME_TAG_UNKNOWN", fmt.Sprintf("Tag ID %d is not in the pinned game tag list.", id))
		}
	}
	root, err := os.OpenRoot(folder.Dir)
	if err != nil {
		add("card.json/game/promoImages", "GAME_IMAGE_UNREADABLE", err.Error())
		return meta, findings
	}
	defer root.Close()
	for _, file := range meta.Game.PromoImages {
		if err := checkPromo(root, file); err != nil {
			add(file, "GAME_IMAGE_INVALID", err.Error())
		}
	}
	return meta, findings
}

func checkPromo(root *os.Root, path string) error {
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
	return nil
}
