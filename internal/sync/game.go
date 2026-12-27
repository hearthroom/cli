package sync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/hearthroom/cli/internal/api"
	"github.com/hearthroom/cli/internal/card"
	"github.com/hearthroom/cli/internal/component"
	"github.com/hearthroom/cli/internal/game"
	"github.com/hearthroom/cli/internal/gamecontract"
	"github.com/hearthroom/cli/internal/media"
)

const gameAssetHashKey = "gameAuthorAsset"
const gamePromoHashKey = "gamePublishedPromoImages"
const gameManifestStart = "/*hr:manifest*/"
const gameManifestEnd = "/*/hr:manifest*/"

func gitHubAssets(meta game.Authoring) bool {
	return meta.Hosting != nil && meta.Hosting.Assets == "github"
}

func saveGameAuthoring(ctx context.Context, c *api.Client, f *card.Folder, roleID string, opts PushOptions) (bool, error) {
	meta := opts.game
	if meta.Game == nil && !meta.ClearGame && meta.Hosting == nil && !meta.HasLock {
		return false, nil
	}
	manifest := meta.Manifest
	lock := meta.Lock
	if lock.Version == 0 {
		lock = component.EmptyLock()
	}
	hosting := opts.gameHosting
	lock.Hosting = hosting
	var promoDigests []string
	if meta.Game != nil {
		for _, name := range meta.Game.PromoImages {
			digest, err := card.FileDigest(filepath.Join(f.Dir, filepath.FromSlash(name)))
			if err != nil {
				return false, err
			}
			promoDigests = append(promoDigests, digest)
		}
	}
	sourceHash := card.Digest([]any{meta.Game, meta.ClearGame, meta.ContractVersion, lock, manifest, promoDigests})
	// An ordinary rules write replaces the previous bootstrap. Restore it
	// even when the game fields and asset bytes did not change.
	if opts.DryRun {
		return opts.needGameUpload || f.State.LocalHashes[gameAssetHashKey] != sourceHash, nil
	}

	var current card.RemoteAsset
	read := url.Values{"roleId": {roleID}}
	if err := c.OpenGet(ctx, "/role/author-asset", read, &current); err != nil {
		return false, fmt.Errorf("read author asset before game save: %w", err)
	}
	alreadyBootstrapped := len(manifest.Assets) == 0 || manifestHasURLs(current.Rules)
	remoteSame := gameAuthoringMatches(current, meta, lock, hosting, &f.State)
	if !opts.needGameUpload && !opts.Force && alreadyBootstrapped && remoteSame && f.State.LocalHashes[gameAssetHashKey] == sourceHash {
		return false, nil
	}
	done := map[string]card.Asset{}
	if gitHubAssets(meta) {
		if err := signGameAssets(ctx, c, roleID, &manifest, *hosting.GitHub); err != nil {
			return false, err
		}
	} else if err := libraryGameAssets(ctx, c, f, &manifest, opts.SkipMedia, done); err != nil {
		return false, err
	}

	body := map[string]any{
		"version": current.Version, "rules": current.Rules, "mountTrigger": current.MountTrigger,
		"mountLayer": current.MountLayer, "pageMode": current.PageMode, "cardFormat": current.CardFormat,
	}
	if !meta.DeclarationOnly {
		body["componentLock"] = lock
		body["hosting"] = hosting
	}
	if current.Rules == nil {
		body["rules"] = []card.DisplayRule{}
	}
	if meta.ClearGame {
		body["game"] = nil
	}
	if meta.Game != nil {
		d := *meta.Game
		d.PromoImages = slices.Clone(d.PromoImages)
		for i, name := range d.PromoImages {
			addr, err := uploadGameAsset(ctx, c, f, name, opts.SkipMedia, done)
			if err != nil {
				return false, err
			}
			d.PromoImages[i] = addr
		}
		gameFields := map[string]any{"engine": d.Engine}
		// An omitted list reuses the author's images. JSON null would clear them.
		if len(d.PromoImages) > 0 {
			gameFields["promoImages"] = d.PromoImages
		}
		if meta.ContractVersion == 2 {
			gameFields["tags"] = d.Tags
			body["gameContractVersion"] = 2
		}
		body["game"] = gameFields
	}
	if len(manifest.Assets) != 0 {
		rules, err := injectManifest(current.Rules, manifest)
		if err != nil {
			return false, err
		}
		body["rules"] = rules
	}
	var saved card.RemoteAsset
	if err := c.OpenPut(ctx, "/role/"+url.PathEscape(roleID)+"/author-asset", body, &saved); err != nil {
		return false, fmt.Errorf("save game metadata after card content: %w", err)
	}
	if meta.ContractVersion == 2 && (saved.GameContractVersion != 2 || !presentJSON(saved.Game)) ||
		!meta.DeclarationOnly && (len(saved.ComponentLock) == 0 || len(saved.Hosting) == 0) {
		return false, errors.New("provider did not confirm the game contract; check that it supports game authoring")
	}
	if f.State.LocalHashes == nil {
		f.State.LocalHashes = map[string]string{}
	}
	if meta.HasLock || meta.Hosting != nil {
		if err := component.SaveLock(f.Dir, lock); err != nil {
			return false, fmt.Errorf("game authoring was saved; could not write the local lock: %w", err)
		}
	}
	f.State.GameContractVersion = meta.ContractVersion
	f.State.AuthorAssetVersion = saved.Version
	// The provider publishes copies at different URLs. Compare future reads
	// with that ordered list, keeping the upload cache for subsequent writes.
	delete(f.State.LocalHashes, gamePromoHashKey)
	if meta.Game != nil && len(meta.Game.PromoImages) > 0 {
		var confirmed game.Declaration
		if json.Unmarshal(saved.Game, &confirmed) == nil && len(confirmed.PromoImages) == len(meta.Game.PromoImages) {
			f.State.LocalHashes[gamePromoHashKey] = card.Digest(confirmed.PromoImages)
		}
	}
	f.State.LocalHashes[gameAssetHashKey] = sourceHash
	return true, f.SaveState()
}

func gameAuthoringMatches(current card.RemoteAsset, meta game.Authoring, lock component.Lock, hosting component.Hosting, state *card.State) bool {
	if !meta.DeclarationOnly {
		var remoteLock component.Lock
		var remoteHosting component.Hosting
		if json.Unmarshal(current.ComponentLock, &remoteLock) != nil || json.Unmarshal(current.Hosting, &remoteHosting) != nil {
			return false
		}
		if card.Digest(remoteLock) != card.Digest(lock) || card.Digest(remoteHosting) != card.Digest(hosting) {
			return false
		}
	}
	if meta.ClearGame {
		return len(current.Game) == 0 || string(current.Game) == "null"
	}
	if meta.Game != nil {
		var remote game.Declaration
		if json.Unmarshal(current.Game, &remote) != nil || remote.Engine != meta.Game.Engine ||
			!slices.Equal(remote.Tags, meta.Game.Tags) ||
			len(meta.Game.PromoImages) > 0 && len(remote.PromoImages) != len(meta.Game.PromoImages) {
			return false
		}
		if hash := state.LocalHashes[gamePromoHashKey]; hash != "" && len(meta.Game.PromoImages) > 0 {
			return card.Digest(remote.PromoImages) == hash
		}
		for i, name := range meta.Game.PromoImages {
			if remote.PromoImages[i] != state.GameAssets["game/"+name].URL {
				return false
			}
		}
		return true
	}
	return true
}

func signedFileOrder(manifest game.AssetManifest) []string {
	keys := make([]string, 0, len(manifest.Assets))
	for key := range manifest.Assets {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func signGameAssets(ctx context.Context, c *api.Client, roleID string, manifest *game.AssetManifest, config component.GitHubHosting) error {
	type requestFile struct {
		Path   string `json:"path"`
		SHA256 string `json:"sha256"`
		Bytes  int64  `json:"bytes"`
	}
	keys := signedFileOrder(*manifest)
	for start := 0; start < len(keys); start += 512 {
		batch := keys[start:min(start+512, len(keys))]
		files := make([]requestFile, 0, len(batch))
		for _, key := range batch {
			a := manifest.Assets[key]
			files = append(files, requestFile{config.Root + "/" + a.Path, a.SHA256, a.Bytes})
		}
		var result struct {
			Files []struct {
				Path string `json:"path"`
				URL  string `json:"url"`
			} `json:"files"`
		}
		body := map[string]any{"repo": config.Repo, "commit": config.Commit, "files": files}
		if err := c.OpenPost(ctx, "/role/"+url.PathEscape(roleID)+"/relay-signatures", body, &result); err != nil {
			return fmt.Errorf("sign game files: %w", err)
		}
		if len(result.Files) != len(files) {
			return errors.New("provider did not return every requested relay signature")
		}
		signed := make(map[string]string, len(files))
		for _, item := range result.Files {
			if _, ok := signed[item.Path]; ok {
				return fmt.Errorf("duplicate relay signature for %s", item.Path)
			}
			signed[item.Path] = item.URL
		}
		for i, file := range files {
			address := signed[file.Path]
			u, err := url.Parse(address)
			if err != nil || u.IsAbs() || u.Host != "" || u.Path != "/gh/"+config.Repo+"/"+config.Commit+"/"+file.Path ||
				u.Query().Get("h") != file.SHA256 || u.Query().Get("n") != strconv.FormatInt(file.Bytes, 10) || u.Query().Get("s") == "" {
				return fmt.Errorf("provider returned an invalid relay signature for %s", file.Path)
			}
			a := manifest.Assets[batch[i]]
			a.URL = address
			manifest.Assets[batch[i]] = a
		}
	}
	return nil
}

func libraryGameAssets(ctx context.Context, c *api.Client, f *card.Folder, manifest *game.AssetManifest, skip bool, done map[string]card.Asset) error {
	for _, key := range signedFileOrder(*manifest) {
		a := manifest.Assets[key]
		address, err := uploadGameAsset(ctx, c, f, "assets/"+a.Path, skip, done)
		if err != nil {
			return err
		}
		a.URL = address
		manifest.Assets[key] = a
	}
	return nil
}

func uploadGameAsset(ctx context.Context, c *api.Client, f *card.Folder, name string, skip bool, done map[string]card.Asset) (string, error) {
	local := filepath.Join(f.Dir, filepath.FromSlash(name))
	sum, err := card.FileDigest(local)
	if err != nil {
		return "", err
	}
	key := "game/" + name
	remote := game.GamePath(name, sum)
	if saved, ok := done[remote]; ok {
		f.State.GameAssets[key] = saved
		return saved.URL, nil
	}
	if prior := f.State.GameAssets[key]; prior.SHA256 == sum && prior.URL != "" {
		done[remote] = prior
		return prior.URL, nil
	}
	if skip {
		return "", fmt.Errorf("%s has no matching saved media URL; rerun without --skip-media", name)
	}
	// Address by file hash so an interrupted retry sends the same bytes to
	// the same path and cannot change a different card's existing media.
	upload, err := media.Upload(ctx, c, local, remote, "")
	if err != nil {
		return "", fmt.Errorf("upload %s: %w", name, err)
	}
	if !strings.HasPrefix(upload.ImageURL, "https://") {
		return "", fmt.Errorf("the provider did not return a library URL for %s", name)
	}
	if f.State.GameAssets == nil {
		f.State.GameAssets = map[string]card.Asset{}
	}
	f.State.GameAssets[key] = card.Asset{SHA256: sum, URL: upload.ImageURL, StorageScope: "library"}
	done[remote] = f.State.GameAssets[key]
	return upload.ImageURL, f.SaveState()
}

func manifestHasURLs(rules []card.DisplayRule) bool {
	for _, rule := range rules {
		manifest, found := extractManifest(rule.Replace)
		if !found {
			continue
		}
		for _, a := range manifest.Assets {
			if !strings.HasPrefix(a.URL, "/gh/") && !strings.HasPrefix(a.URL, "https://") {
				return false
			}
		}
		return len(manifest.Assets) != 0
	}
	return false
}

func extractManifest(rule string) (game.AssetManifest, bool) {
	_, body, ok := strings.Cut(rule, gameManifestStart)
	if !ok {
		return game.AssetManifest{}, false
	}
	payload, _, ok := strings.Cut(body, gameManifestEnd)
	var manifest game.AssetManifest
	if !ok || json.Unmarshal([]byte(payload), &manifest) != nil {
		return game.AssetManifest{}, false
	}
	return manifest, true
}

func injectManifest(rules []card.DisplayRule, manifest game.AssetManifest) ([]card.DisplayRule, error) {
	data, err := json.Marshal(manifest)
	if err != nil {
		return nil, err
	}
	if err := gamecontract.Validate("assets-manifest", data); err != nil {
		return nil, err
	}
	injected := 0
	out := slices.Clone(rules)
	for i := range out {
		before, rest, ok := strings.Cut(out[i].Replace, gameManifestStart)
		if !ok {
			continue
		}
		_, after, ok := strings.Cut(rest, gameManifestEnd)
		if !ok || strings.Contains(after, gameManifestStart) {
			return nil, errors.New("rules.json: an asset manifest marker is incomplete or repeated")
		}
		out[i].Replace = before + gameManifestStart + string(data) + gameManifestEnd + after
		injected++
	}
	if injected != 1 {
		return nil, errors.New("rules.json: use one game launch rule with /*hr:manifest*/ and /*/hr:manifest*/")
	}
	return out, nil
}
