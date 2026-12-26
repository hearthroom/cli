// Package sync moves card folders to and from the provider.
package sync

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/hearthroom/cli/internal/api"
	"github.com/hearthroom/cli/internal/card"
	"github.com/hearthroom/cli/internal/component"
	"github.com/hearthroom/cli/internal/game"
	"github.com/hearthroom/cli/internal/media"
)

// PushOptions control a push.
type PushOptions struct {
	// To targets an owned card instead of a trial card.
	To string
	// Create makes a new unlisted card and targets it (implies owned).
	Create bool
	// Evict frees a trial slot when all are used.
	Evict bool
	// DryRun computes what would be sent without sending.
	DryRun bool
	// Force sends every section even if the hash is unchanged.
	Force bool
	// Prune permits deleting CLI-managed entries removed from the local file.
	Prune bool
	// SkipMedia leaves assets alone and keeps previously recorded URLs.
	SkipMedia bool
	// RefreshManifest regenerates assets/manifest.json before checking and pushing a game card.
	RefreshManifest bool
	// Concurrency is the number of parallel media uploads (0: the default).
	Concurrency int
	// Progress, when set, is told about every finished media upload.
	Progress func(media.Progress)
	// GroupProgress reports entries split before any writes.
	GroupProgress     func(GroupedEntry)
	contextKey        string
	mainRecall        *bool
	limits            pushLimits
	sourceKeys        [][]string
	entryKeys         []string
	remoteBookID      string
	remoteBookName    string
	remoteBookVersion int32
	remoteBookBound   bool
	checkedBindings   bool
	newCardImage      bool // a card picture is uploaded by this push (in a preview: would be)
	game              game.Authoring
	gameManifest      game.AssetManifest
	gameHosting       component.Hosting
}

// PushResult reports what happened.
type PushResult struct {
	Contexts       []ContextPreflight `json:"contexts,omitempty"`
	ContextQuotes  []ContextQuote     `json:"contextQuotes,omitempty"`
	PruneEntries   []string           `json:"pruneEntries,omitempty"`
	Grouped        []GroupedEntry     `json:"grouped,omitempty"`
	Warnings       []string           `json:"warnings,omitempty"`
	Target         string             `json:"target"`
	RoleID         string             `json:"roleId"`
	RoleVisibility string             `json:"roleVisibility,omitempty"`
	TrialKey       string             `json:"trialKey,omitempty"`
	Created        bool               `json:"created"`
	ExpiresAt      string             `json:"expiresAt,omitempty"`
	Changed        []string           `json:"changed"`
	Unchanged      []string           `json:"unchanged"`
	Skipped        []string           `json:"skipped,omitempty"`
	// Kept: files the folder does not have, whose content the card keeps.
	Kept []string `json:"kept,omitempty"`
	// Cleared: files this folder pushed or pulled before that are now removed or empty, so the
	// card's content is cleared (with DryRun, would be).
	Cleared []card.ClearedFile `json:"cleared,omitempty"`
	// OpeningModeReset: the card opened on a page it no longer has, so chats start from the
	// opening message again.
	OpeningModeReset bool              `json:"openingModeReset,omitempty"`
	Assets           []media.Outcome   `json:"assets,omitempty"`
	MediaDir         string            `json:"mediaFolder,omitempty"`
	Slots            map[string]any    `json:"slots,omitempty"`
	Sections         map[string]string `json:"sections,omitempty"`
	DryRun           bool              `json:"dryRun,omitempty"`
	RulesTotal       *RuleTotalSize    `json:"rulesTotal,omitempty"`
	Rules            []RuleSize        `json:"rules,omitempty"`
	AssetError       bool              `json:"assetErrors,omitempty"`
}

var trialKeyRe = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

// trialKeyFor derives a stable-looking key from the folder name plus a random
// suffix so two folders with the same name do not collide.
func trialKeyFor(dir string) (string, error) {
	base := trialKeyRe.ReplaceAllString(filepath.Base(dir), "-")
	base = strings.Trim(base, "-_")
	if base == "" {
		base = "card"
	}
	if len(base) > 40 {
		base = base[:40]
	}
	var buf [4]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return base + "-" + hex.EncodeToString(buf[:]), nil
}

// Push syncs the folder. It saves the folder state on success and on partial
// failure (so already-uploaded assets are not re-uploaded).
func Push(ctx context.Context, c *api.Client, f *card.Folder, opts PushOptions) (*PushResult, error) {
	if opts.DryRun {
		return pushCard(ctx, c, f, opts)
	}
	_, hasGame := f.Manifest.Extra["game"]
	_, hasHosting := f.Manifest.Extra["hosting"]
	_, lockErr := os.Lstat(filepath.Join(f.Dir, component.LockFile))
	if !hasGame && !hasHosting && errors.Is(lockErr, os.ErrNotExist) {
		return pushCard(ctx, c, f, opts)
	}
	var result *PushResult
	err := component.WithLock(f.Dir, func() error {
		var err error
		result, err = pushCard(ctx, c, f, opts)
		return err
	})
	return result, err
}

func pushCard(ctx context.Context, c *api.Client, f *card.Folder, opts PushOptions) (*PushResult, error) {
	res := &PushResult{DryRun: opts.DryRun}
	if opts.DryRun {
		clone := *f
		raw, err := json.Marshal(f.State)
		if err != nil {
			return nil, err
		}
		clone.State = card.State{}
		if err := json.Unmarshal(raw, &clone.State); err != nil {
			return nil, err
		}
		f = &clone
	}

	// Work with remote identities without changing the author's source object or files.
	if f.Lorebook != nil {
		original := f.Lorebook
		book := *original
		book.Entries = append([]card.LorebookEntry(nil), original.Entries...)
		f.Lorebook = &book
		defer func() { f.Lorebook = original }()
		opts.sourceKeys = lorebookSourceKeys(original)
		sameTarget := f.State.Target == "owned" && (opts.To == "" || opts.To == f.State.RoleID) && (!opts.Create || f.State.OwnedPushPending)
		if sameTarget {
			for i := range book.Entries {
				if f.State.IgnoreLocalLorebook {
					book.Entries[i].ID = ""
				}
				for _, key := range opts.sourceKeys[i] {
					// An explicit source ID is authoritative unless this target has
					// already mapped it (for example after --create).
					if original.Entries[i].ID != "" && key != "id:"+original.Entries[i].ID {
						continue
					}
					if id := f.State.LorebookSourceIDs[key]; id != "" {
						book.Entries[i].ID = id
						break
					}
				}
			}
		}
	}

	if opts.Create && opts.To != "" {
		return nil, errors.New("--create and --to cannot be combined")
	}
	if err := card.CheckLanguage(f.Manifest.Language); err != nil {
		return nil, fmt.Errorf("%s: %w", card.ManifestFile, err)
	}
	var findings []game.Finding
	opts.game, findings = game.Check(f, false)
	if len(findings) != 0 {
		errs := make([]error, len(findings))
		for i := range findings {
			errs[i] = findings[i]
		}
		return nil, errors.Join(errs...)
	}
	if !opts.game.DeclarationOnly && (opts.game.Game != nil || opts.game.ClearGame || opts.game.Hosting != nil || opts.game.HasLock) {
		var manifest game.AssetManifest
		if opts.RefreshManifest {
			var err error
			manifest, err = game.Manifest(f.Dir)
			if err != nil {
				return nil, fmt.Errorf("prepare game asset manifest: %w", err)
			}
			if !opts.DryRun {
				if err := game.SaveAssets(f.Dir, manifest); err != nil {
					return nil, fmt.Errorf("save game asset manifest: %w", err)
				}
			}
		} else {
			if err := game.CheckAssetManifest(f.Dir); err != nil {
				return nil, fmt.Errorf("verify game asset manifest: %w", err)
			}
			var err error
			manifest, err = game.Manifest(f.Dir)
			if err != nil {
				return nil, fmt.Errorf("prepare game asset manifest: %w", err)
			}
		}
		opts.gameManifest = manifest
		opts.gameHosting = component.Hosting{Assets: "library"}
		if opts.game.Hosting != nil {
			opts.gameHosting = *opts.game.Hosting
		}
		if gitHubAssets(opts.game) {
			config := *opts.gameHosting.GitHub
			if old := opts.game.Lock.Hosting.GitHub; old != nil && strings.EqualFold(old.Repo, config.Repo) &&
				old.Ref == config.Ref && old.Root == config.Root {
				config.Commit = old.Commit
			}
			gh := component.NewGitHub(c.HTTP)
			pin, err := game.VerifyGitHub(ctx, gh, manifest, config)
			if err != nil && config.Commit != "" {
				config.Commit = ""
				pin, err = game.VerifyGitHub(ctx, gh, manifest, config)
			}
			if err != nil {
				return nil, err
			}
			opts.gameHosting.GitHub = &pin
		}
	}
	opts.limits.TrialMaxEntries = 1000
	owned := opts.Create || opts.To != "" || (f.State.Target == "owned" && f.State.RoleID != "")
	if opts.To != "" && f.State.RoleID != "" && f.State.RoleID != opts.To && f.State.Target == "owned" && !opts.Force {
		return nil, fmt.Errorf("this folder is linked to card %s; pass --to %s again with --force to relink", f.State.RoleID, opts.To)
	}

	if f.State.API != "" && !c.MatchesAPI(f.State.API) && f.State.RoleID != "" {
		return nil, errors.New("this folder is linked to a different provider; use a separate folder for another provider")
	}
	language := f.Manifest.Language
	target := opts.To
	if target == "" && (!opts.Create || f.State.OwnedPushPending) {
		target = f.State.RoleID
	}
	// A lost first PUT reply leaves only the trial key in local state. Resolve
	// it before replacing the document so omitted fields can still be preserved.
	if !owned && target == "" && f.State.TrialKey != "" {
		var trial trialResponse
		err := c.OpenGet(ctx, "/trial-cards/"+url.PathEscape(f.State.TrialKey), nil, &trial)
		if err != nil && !api.IsStatus(err, 404) {
			return nil, fmt.Errorf("read trial card before push: %w", err)
		}
		if err == nil {
			if trial.RoleID == "" {
				return nil, errors.New("The provider did not identify the existing trial card. Push stopped; retry after checking the provider response.")
			}
			target = trial.RoleID
		}
	}
	var remote card.RemoteDetail
	if target != "" {
		if err := c.OpenGet(ctx, "/role/detail", url.Values{"roleId": {target}}, &remote); err != nil && (owned || !api.IsStatus(err, 404)) {
			return nil, err
		}
		if remote.Language != "" {
			language = remote.Language
			if _, switches := switchableScript(f); owned && switches && language != "zh-Hant" && language != "zh-Hans" {
				return nil, preflightErrorf("card.json: language for this existing card has an unsupported value %q. Use %s.", f.Manifest.Language, language)
			}
		}
	}
	// Check all URL-independent constraints even when a provider assigns media URLs only on upload.
	pre, err := f.Build(StoredURLs(f))
	if err != nil {
		return nil, err
	}
	if _, err := preflight(f, pre, language, false); err != nil {
		return nil, err
	}
	if err := remoteContextPreflight(ctx, c, f, pre, target, res); err != nil {
		return nil, err
	}
	// Preflight happens before media or remote mutations.
	if f.Lorebook != nil {
		limits, err := readPushLimits(ctx, c)
		if err != nil {
			return nil, err
		}
		opts.limits = limits
		limit := limits.EntryContentMaxByLanguage[f.Manifest.Language]
		if limit <= 0 {
			return nil, errors.New("provider did not publish a content limit for this card language")
		}
		if owned && (!opts.Create || f.State.OwnedPushPending) {
			target := f.State.RoleID
			if opts.To != "" {
				target = opts.To
			}
			sameCard := target != "" && target == f.State.RoleID && f.State.Target == "owned"
			preDigests := pre.Digests()
			lorebookChanged := opts.Force || !sameCard || f.State.LorebookUpload != nil || f.State.LocalHashes[card.SectionWorldbook] != preDigests[card.SectionWorldbook]
			bookID := ""
			if sameCard {
				bookID = f.State.LorebookID
			}
			if target != "" {
				if n := limits.EntryContentMaxByLanguage[language]; n > 0 {
					limit = n
				}
				if bookID == "" || (sameCard && lorebookChanged) {
					bookID, err = checkOwnedBoundLorebook(ctx, c, f, target, bookID, sameCard, &opts, res)
					if err != nil {
						return nil, err
					}
				}
			}
			if bookID != "" {
				var detail worldbookDetailOutput
				if err := c.OpenGet(ctx, "/worldbook/detail", url.Values{"worldbookId": {bookID}}, &detail); err != nil {
					return nil, err
				}
				if detail.EntryContentMax > 0 {
					limit = detail.EntryContentMax
				}
				opts.remoteBookID = bookID
				if detail.Name != "" {
					opts.remoteBookName = detail.Name
				}
				opts.remoteBookVersion = detail.Version
			}
		}
		opts.limits.entryMax = limit

	}

	if f.Lorebooks != nil {
		if f.Lorebook == nil {
			limits, err := readPushLimits(ctx, c)
			if err != nil {
				return nil, err
			}
			opts.limits = limits
			opts.limits.entryMax = limits.EntryContentMaxByLanguage[language]
		}
		if err := preflightNamedPayloads(f, &pre, owned, opts.limits, nil); err != nil {
			return nil, err
		}
	}

	// A local card picture must have an owned source identity before upload.
	target, err = ensureCardImageTarget(ctx, c, f, target, owned, opts, res)
	if err != nil {
		return nil, err
	}
	// Completion may have committed before its reply was lost. Author detail
	// is authoritative; do not submit a changed completion fingerprint again.
	if owned && f.State.CardImageProvision != nil && remote.Provisioning != nil && !*remote.Provisioning {
		f.State.CardImageProvision = nil
		if err = f.SaveState(); err != nil {
			return nil, err
		}
	}
	// Media first: the payload needs the served URLs.
	urls := StoredURLs(f)
	if !opts.SkipMedia && !gitHubAssets(opts.game) {
		present, _ := f.LibraryAssetRefs()
		if len(present) > 0 || len(f.State.Assets) > 0 {
			caps, err := media.Probe(ctx, c)
			if err != nil {
				return nil, err
			}
			planned, plannedOutcomes, err := media.Sync(ctx, c, f, caps, media.SyncOptions{DryRun: true, LibraryOnly: true})
			if err != nil {
				return nil, err
			}
			previewURLs := StoredURLs(f)
			for k, v := range planned {
				previewURLs[k] = v
			}
			exact := true
			for _, o := range plannedOutcomes {
				if o.Uploaded && o.URL == "" && textReferences(f, o.Path) {
					exact = false
					if opts.DryRun {
						return nil, fmt.Errorf("Exact rewritten sizes are unavailable because the provider assigns a URL for %s only after upload. Run push without --dry-run to upload media and check sizes before writing card content.", o.Path)
					}
				}
			}
			preview, err := f.Build(previewURLs)
			if err != nil {
				return nil, err
			}
			if _, err := preflight(f, preview, language, exact); err != nil {
				return nil, err
			}
			if preview.Worldbook != nil {
				preview.Worldbook, _, _ = prepareEntries(f, preview.Worldbook, opts.limits.entryMax)
			}
			if err := preflightPrepared(preview, owned, opts.limits.entryMax, opts.limits.TrialMaxEntries, opts.Evict); exact && err != nil {
				return nil, err
			}

			synced, outcomes, err := media.Sync(ctx, c, f, caps, media.SyncOptions{
				LibraryOnly: true,
				DryRun:      opts.DryRun,
				Concurrency: opts.Concurrency,
				Save:        f.SaveState,
				Progress:    opts.Progress,
			})
			if err != nil {
				return nil, err
			}
			for k, v := range synced {
				urls[k] = v
			}
			res.Assets = outcomes
			res.MediaDir, _, _ = media.Folder(f)
			for _, o := range outcomes {
				if o.Err != "" {
					res.AssetError = true
					if textReferences(f, o.Path) {
						return nil, fmt.Errorf("Exact rewritten sizes could not be checked because no media URL is available for %s (%s). Resolve the media upload before pushing again. No card content was written.", o.Path, o.Err)
					}
				}
			}
			if !opts.DryRun {
				_ = f.SaveState()
			}
		}
	}

	cardImages, imageOutcomes, err := syncCardImages(ctx, c, f, target, opts)
	if err != nil {
		return nil, err
	}
	res.Assets = append(res.Assets, imageOutcomes...)
	opts.newCardImage = slices.ContainsFunc(imageOutcomes, func(o media.Outcome) bool { return o.Uploaded })
	payload, err := f.Build(urls)
	if err != nil {
		return nil, err
	}
	for key, value := range cardImages {
		payload.Card[key] = value
	}
	res.Rules, err = preflight(f, payload, language, true)
	if err != nil {
		return nil, err
	}
	res.RulesTotal = ruleTotal(payload)
	digests := payload.Digests()
	if payload.Worldbook != nil {
		if owned && (!opts.Create || f.State.OwnedPushPending) && !opts.checkedBindings {
			sameCard := target != "" && target == f.State.RoleID && f.State.Target == "owned"
			if sameCard && f.State.LorebookID != "" && f.State.LocalHashes[card.SectionWorldbook] != digests[card.SectionWorldbook] {
				prevBookID := f.State.LorebookID
				bookID, err := checkOwnedBoundLorebook(ctx, c, f, target, prevBookID, true, &opts, res)
				if err != nil {
					return nil, err
				}
				if bookID != prevBookID {
					opts.remoteBookID = bookID
					opts.remoteBookVersion = 0
					if bookID != "" {
						var detail worldbookDetailOutput
						if err := c.OpenGet(ctx, "/worldbook/detail", url.Values{"worldbookId": {bookID}}, &detail); err != nil {
							return nil, err
						}
						if detail.EntryContentMax > 0 {
							opts.limits.entryMax = detail.EntryContentMax
						}
						if detail.Name != "" {
							opts.remoteBookName = detail.Name
						}
						opts.remoteBookVersion = detail.Version
					}
				}
			}
		}
		payload.Worldbook, opts.entryKeys, res.Grouped = prepareEntries(f, payload.Worldbook, opts.limits.entryMax)
	}

	if err := preflightNamedPayloads(f, &payload, owned, opts.limits, res); err != nil {
		return nil, err
	}

	if err := preflightPrepared(payload, owned, opts.limits.entryMax, opts.limits.TrialMaxEntries, opts.Evict); err != nil {
		return nil, err
	}
	for _, g := range res.Grouped {
		if opts.GroupProgress != nil {
			opts.GroupProgress(g)
		}
	}
	if owned {
		return pushOwned(ctx, c, f, payload, digests, opts, res, remote)
	}
	// Trial PUT replaces the entire welcome. Carry forward fields absent locally,
	// without including remote values in local change-detection hashes.
	if target != "" {
		welcome := map[string]any{"roleWelcome": remote.RoleWelcome, "alternates": append([]string{}, remote.RoleWelcomeAlts...), "prologue": append([]string{}, remote.RolePrologue...)}
		for k, v := range payload.Welcome {
			welcome[k] = v
		}
		payload.Welcome = welcome
	}
	return pushTrial(ctx, c, f, payload, digests, opts, res, target)
}

type trialResponse struct {
	ClientKey    string            `json:"clientKey"`
	RoleID       string            `json:"roleId"`
	Created      bool              `json:"created"`
	ExpiresAt    string            `json:"expiresAt"`
	Slots        map[string]any    `json:"slots"`
	Sections     map[string]string `json:"sections"`
	Changed      []string          `json:"changed"`
	ModelNotices []modelNotice     `json:"modelNotices"`
	Worldbooks   map[string]struct {
		WorldbookID string `json:"worldbookId"`
	} `json:"worldbooks"`
	Worldbook *struct {
		WorldbookID string `json:"worldbookId"`
	} `json:"worldbook"`
}

func pushTrial(ctx context.Context, c *api.Client, f *card.Folder, p card.Payload, digests map[string]string, opts PushOptions, res *PushResult, target string) (*PushResult, error) {
	res.Target = "trial"
	if f.State.TrialKey == "" {
		key, err := trialKeyFor(f.Dir)
		if err != nil {
			return nil, err
		}
		f.State.TrialKey = key
		if !opts.DryRun {
			if err := f.SaveState(); err != nil {
				return nil, err
			}
		}
	}
	res.TrialKey = f.State.TrialKey
	body := map[string]any{"name": p.Name}
	if opts.Evict {
		body["evict"] = true
	}
	// The trial document is whole-card: an omitted welcome, worldbook or
	// authorAsset section is cleared on the server, so every present section
	// is always sent and the server reports which ones actually changed by
	// content hash. Only `card` may be omitted, and there is no reason to.
	// A folder that never had rules.json reads the stored rules and sends them back below.
	present := []string{}
	var wireAsset map[string]any
	var largePage *string
	for _, s := range card.Sections {
		if sec := p.Section(s); sec != nil {
			if s == card.SectionAuthorAsset {
				wireAsset, largePage = wireAuthorAsset(f, sec)
				sec = wireAsset
			}
			body[s] = sec
			present = append(present, s)
		}
	}
	if target != "" {
		res.Cleared = f.ClearedAuthorFiles()
	}
	if target != "" && needsStoredAsset(f) {
		cur, err := readStoredAsset(ctx, c, target)
		if err != nil && !api.IsStatus(err, 404) { // 404: the trial card expired and is created again
			return nil, fmt.Errorf("read the card's display rules before push: %w", err)
		}
		if err == nil && cur.Version != 0 {
			if keepsRules(f) {
				if wireAsset == nil {
					wireAsset = map[string]any{}
					body[card.SectionAuthorAsset] = wireAsset
				}
				cur.keepRules(wireAsset)
			}
			res.Kept, res.Cleared = cur.compare(f)
			opening, choices := openingAfterPush(p, card.RemoteDetail{}) // p already carries the stored ones
			if res.OpeningModeReset = cur.resetsOpeningMode(f, res.Cleared, opening, choices); res.OpeningModeReset {
				wireAsset["openingMode"] = "greeting"
			}
		}
	}
	previousRole := f.State.RoleID
	res.Changed = []string{}
	res.Unchanged = []string{}
	if opts.DryRun {
		for _, s := range present {
			if opts.Force || f.State.LocalHashes[s] != digests[s] || f.State.RoleID == "" || s == card.SectionCard && opts.newCardImage {
				res.Changed = append(res.Changed, s)
			} else {
				res.Unchanged = append(res.Unchanged, s)
			}
		}
		if p.StateRemoved && (opts.Force || f.State.LocalHashes[card.SectionState] != digests[card.SectionState]) {
			res.Changed = append(res.Changed, card.SectionState)
		}
		res.RoleID = f.State.RoleID
		return res, nil
	}
	var tr trialResponse
	if err := c.OpenPutLanguage(ctx, "/trial-cards/"+url.PathEscape(f.State.TrialKey), f.Manifest.Language, body, &tr); err != nil {
		if api.IsStatus(err, 409) {
			return nil, fmt.Errorf("%w\nAll trial slots are in use; pass --evict to free the least recently used one", err)
		}
		return nil, openingPageRejected(stateRejected(err, true))
	}
	res.noteModels(tr.ModelNotices)
	f.State.Target = "trial"
	f.State.RoleID = tr.RoleID
	f.State.API = c.API
	f.State.Sections = tr.Sections
	if f.State.LocalHashes == nil {
		f.State.LocalHashes = map[string]string{}
	}
	if previousRole != tr.RoleID {
		delete(f.State.LocalHashes, openingPageHashKey)
	}
	// The trial PUT ignores image fields. Keep the card pending until its
	// separate document write succeeds, even if an opening page fails first.
	images := trialImageFields(p.Card)
	mediaDigest := card.Digest(images)
	writeImages := len(images) > 0 && (opts.Force || f.State.LocalHashes["media"] != mediaDigest)
	for s, d := range digests {
		if s == card.SectionCard && writeImages {
			delete(f.State.LocalHashes, s)
		} else if s != card.SectionAuthorAsset {
			f.State.LocalHashes[s] = d
		}
	}
	// The trial document is capped well below the largest opening page, so a large page follows
	// it with the raw upload once the trial card exists.
	if largePageChanged(f, largePage, opts.Force) {
		var cur card.RemoteAsset
		err := c.OpenGet(ctx, "/role/author-asset", url.Values{"roleId": {tr.RoleID}}, &cur)
		if err == nil {
			_, err = putOpeningPage(ctx, c, tr.RoleID, cur.Version, *largePage)
		}
		if err != nil {
			delete(f.State.LocalHashes, card.SectionAuthorAsset)
			f.RecordAuthorFiles() // the document above saved these
			_ = f.SaveState()
			return nil, err
		}
		if !slices.Contains(tr.Changed, card.SectionAuthorAsset) {
			tr.Changed = append(tr.Changed, card.SectionAuthorAsset)
		}
	}
	if d, ok := digests[card.SectionAuthorAsset]; ok {
		f.State.LocalHashes[card.SectionAuthorAsset] = d
		noteAuthorAsset(f, p.AuthorAsset, wireAsset, largePage)
	}
	if tr.Worldbook != nil && tr.Worldbook.WorldbookID != "" {
		f.State.LorebookID = tr.Worldbook.WorldbookID
	}

	if tr.Worldbooks != nil {
		f.State.Lorebooks = map[string]card.LorebookSync{}
		for key, book := range tr.Worldbooks {
			f.State.Lorebooks[key] = card.LorebookSync{ID: book.WorldbookID, Digest: card.Digest(p.Worldbooks[key])}
		}
	}
	if writeImages {
		if err := c.OpenPost(ctx, "/role/"+tr.RoleID+"/document", map[string]any{"fields": images}, nil); err != nil {
			_ = f.SaveState()
			return nil, fmt.Errorf("set card media: %w", err)
		}
		f.State.LocalHashes[card.SectionCard] = digests[card.SectionCard]
		f.State.LocalHashes["media"] = mediaDigest
		tr.Changed = append(tr.Changed, "media")
	}
	if changed, err := saveGameAuthoring(ctx, c, f, tr.RoleID, opts); err != nil {
		_ = f.SaveState()
		return nil, err
	} else if changed {
		tr.Changed = append(tr.Changed, gameAssetHashKey)
	}
	if f.State.CardImageProvision != nil && f.State.CardImageProvision.Target == "trial" {
		f.State.CardImageProvision = nil
	}
	if err := f.SaveState(); err != nil {
		return nil, err
	}
	res.RoleID = tr.RoleID
	res.Created = res.Created || tr.Created
	res.ExpiresAt = tr.ExpiresAt
	res.Slots = tr.Slots
	res.Sections = tr.Sections
	changed := map[string]bool{}
	for _, s := range tr.Changed {
		changed[s] = true
	}
	res.Changed = tr.Changed
	if res.Changed == nil {
		res.Changed = []string{}
	}
	for _, s := range present {
		if !changed[s] {
			res.Unchanged = append(res.Unchanged, s)
		}
	}
	return res, nil
}

type roleOutput struct {
	Visibility string `json:"roleVisibility"`
	RoleID     string `json:"roleId"`
}

const coverFlagHashKey = "coverSensitive"

func pushOwned(ctx context.Context, c *api.Client, f *card.Folder, p card.Payload, digests map[string]string, opts PushOptions, res *PushResult, remote card.RemoteDetail) (result *PushResult, pushErr error) {
	rulesSaved := false
	defer func() {
		if rulesSaved && pushErr != nil {
			pushErr = fmt.Errorf("Display rules were saved, but the push is incomplete: %w", pushErr)
		}
	}()
	res.Target = "owned"
	roleID := f.State.RoleID
	if opts.To != "" {
		roleID = opts.To
	}
	newTarget := roleID != f.State.RoleID || f.State.Target != "owned" || (opts.Create && !f.State.OwnedPushPending)
	coverFlag := ""
	if f.Manifest.CoverSensitive != nil {
		coverFlag = strconv.FormatBool(*f.Manifest.CoverSensitive)
	}
	coverChanged := coverFlag != "" && (newTarget || opts.Force || f.State.LocalHashes[coverFlagHashKey] != coverFlag)
	if opts.DryRun {
		look := *f
		if newTarget {
			look.State.ForgetAuthorFiles()
		}
		res.Cleared = look.ClearedAuthorFiles()
		existing := roleID != "" && (!opts.Create || f.State.OwnedPushPending)
		sends := newTarget || opts.Force || len(res.Cleared) > 0 || f.State.LocalHashes[card.SectionAuthorAsset] != digests[card.SectionAuthorAsset]
		if p.AuthorAsset != nil && existing && sends && needsStoredAsset(&look) {
			cur, err := readStoredAsset(ctx, c, roleID)
			if err != nil {
				return nil, fmt.Errorf("read the card's display rules before push: %w", err)
			}
			res.Kept, res.Cleared = cur.compare(&look)
			opening, choices := openingAfterPush(p, remote)
			res.OpeningModeReset = cur.resetsOpeningMode(&look, res.Cleared, opening, choices)
		}
		if coverChanged {
			res.Changed = append(res.Changed, coverFlagHashKey)
		}
		for _, s := range card.Sections {
			if p.Section(s) == nil && !(s == card.SectionState && p.StateRemoved) {
				continue
			}
			differs := f.State.LocalHashes[s] != OwnedDigest(f, digests, s)
			switch s {
			case card.SectionAuthorAsset:
				differs = sends
			case card.SectionCard:
				differs = differs || opts.newCardImage
			}
			if s == card.SectionWelcome && (newTarget || opts.Force || differs) {
				readFrom := roleID
				if !existing {
					readFrom = ""
				}
				ok, err := welcomeAccepted(ctx, c, f, ownedWelcome(p, remote), remote, readFrom, func(asset card.RemoteAsset) bool {
					if p.AuthorAsset != nil && sends {
						asset = openingAfterSave(asset, f, res)
					}
					return asset.OpeningMode == "page" || strings.TrimSpace(asset.OpeningPage) != ""
				})
				if err != nil {
					return nil, err
				}
				if !ok {
					res.Skipped = append(res.Skipped, welcomeSkipped)
					continue
				}
			}
			if newTarget || opts.Force || differs {
				res.Changed = append(res.Changed, s)
			} else {
				res.Unchanged = append(res.Unchanged, s)
			}
		}
		res.RoleID = roleID
		if p.Worldbook != nil && (newTarget || opts.Force || f.State.LocalHashes[card.SectionWorldbook] != digests[card.SectionWorldbook]) {
			var err error
			res.PruneEntries, err = previewLorebook(ctx, c, f, roleID, p.Worldbook, opts)
			if err != nil {
				return nil, err
			}
		}
		return res, nil
	}
	if (opts.Create && !f.State.OwnedPushPending) || roleID == "" {
		body := map[string]any{"roleName": p.Name, "origin": "hearthroom", "visibility": "unlisted"}
		if f.Manifest.Language != "" {
			body["language"] = f.Manifest.Language
		}
		if f.Manifest.Type != "" {
			body["cardType"] = f.Manifest.Type
		}
		var out roleOutput
		if err := c.OpenPost(ctx, "/role", body, &out); err != nil {
			return nil, fmt.Errorf("create card: %w", err)
		}
		roleID = out.RoleID
		if roleID == "" {
			return nil, errors.New("create card: no id in response")
		}
		res.Created = true
		res.RoleVisibility = out.Visibility
		// Persist identity before follow-up work, including compatibility visibility.
		f.State.RoleID, f.State.Target, f.State.API = roleID, "owned", c.API
		f.State.LocalHashes = map[string]string{}
		f.State.OwnedPushPending = true
		f.State.PrivatePending = false
		f.State.ResetLorebook()
		f.State.IgnoreLocalLorebook = true
		if f.Lorebook != nil {
			f.Lorebook.ID = ""
			for i := range f.Lorebook.Entries {
				f.Lorebook.Entries[i].ID = ""
			}
		}
		f.State.ForgetAuthorFiles()
		if err := f.SaveState(); err != nil {
			return nil, err
		}

	}
	if roleID != f.State.RoleID || f.State.Target != "owned" {
		// The section hashes describe what the previous target holds (a trial
		// card, or another owned card). Against a new target they would make
		// every section look unchanged and leave the card empty.
		f.State.LocalHashes = map[string]string{}
		f.State.ResetLorebook()
		f.State.IgnoreLocalLorebook = true
		f.State.ForgetAuthorFiles()
		f.State.PrivatePending = false
		if f.Lorebook != nil {
			f.Lorebook.ID = ""
		}
	}
	// Older clients recorded a compatibility request to make the created card
	// private. Resuming content must preserve the author's current visibility;
	// never replay that stale implicit request over a later explicit choice.
	f.State.PrivatePending = false

	f.State.Target = "owned"
	f.State.RoleID = roleID
	f.State.API = c.API
	res.RoleID = roleID
	f.State.OwnedPushPending = true
	if err := f.SaveState(); err != nil {
		return nil, err
	}
	if f.State.LocalHashes == nil {
		f.State.LocalHashes = map[string]string{}
	}
	changed := func(s string) bool {
		return opts.Force || f.State.LocalHashes[s] != digests[s]
	}

	// display rules
	if p.AuthorAsset != nil {
		cleared := f.ClearedAuthorFiles()
		if changed(card.SectionAuthorAsset) || len(cleared) > 0 {
			body, largePage := wireAuthorAsset(f, p.AuthorAsset)
			wire := make(map[string]any, len(body))
			for k, v := range body {
				wire[k] = v
			}
			// use makes the save build on what the card holds now.
			use := func(cur storedAsset) {
				body["version"] = cur.Version
				if keepsRules(f) {
					for _, k := range rulesFields { // drop what an earlier read put there
						delete(body, k)
						if v, ok := wire[k]; ok {
							body[k] = v
						}
					}
					cur.keepRules(body)
				}
				res.Kept, cleared = cur.compare(f)
				opening, choices := openingAfterPush(p, remote)
				if res.OpeningModeReset = cur.resetsOpeningMode(f, cleared, opening, choices); res.OpeningModeReset {
					body["openingMode"] = "greeting"
				} else if _, ok := wire["openingMode"]; !ok {
					delete(body, "openingMode")
				}
			}
			body["version"] = f.State.AuthorAssetVersion
			if needsStoredAsset(f) && !res.Created {
				cur, err := readStoredAsset(ctx, c, roleID)
				if err != nil {
					return nil, fmt.Errorf("read the card's display rules before push: %w", err)
				}
				use(cur)
			}
			var out struct {
				Version int64 `json:"version"`
			}
			err := c.OpenPut(ctx, "/role/"+roleID+"/author-asset", body, &out)
			if api.IsStatus(err, 409) {
				// First save on a card that already has rules, or a stale version: read and retry once.
				if cur, rerr := readStoredAsset(ctx, c, roleID); rerr == nil {
					use(cur)
					err = c.OpenPut(ctx, "/role/"+roleID+"/author-asset", body, &out)
				}
			}
			if err != nil {
				return nil, fmt.Errorf("Display rules were not confirmed as saved. This push stopped before writing configuration text, openings, or Lorebook entries. Check the saved rules before pushing again: %w", openingPageRejected(err))
			}
			if out.Version != 0 {
				f.State.AuthorAssetVersion = out.Version
			} else {
				f.State.AuthorAssetVersion++
			}
			// A large page follows with the raw upload, under the version this save produced. Until it
			// is confirmed the section stays unsynced, so a rerun sends both again.
			if largePageChanged(f, largePage, opts.Force) {
				f.RecordAuthorFiles()
				if err := f.SaveState(); err != nil {
					return nil, err
				}
				v, err := putOpeningPage(ctx, c, roleID, f.State.AuthorAssetVersion, *largePage)
				if err != nil {
					return nil, fmt.Errorf("Display rules were saved, but the opening page was not; push again to send it: %w", err)
				}
				f.State.AuthorAssetVersion = v
			}
			noteAuthorAsset(f, p.AuthorAsset, wire, largePage)
			f.State.LocalHashes[card.SectionAuthorAsset] = digests[card.SectionAuthorAsset]
			// Persist accepted rules before another section can fail. A retry must not resend them.
			if err := f.SaveState(); err != nil {
				return nil, err
			}
			rulesSaved = true
			res.Cleared = cleared
			res.Changed = append(res.Changed, card.SectionAuthorAsset)
		} else {
			f.RecordAuthorFiles()
			res.Unchanged = append(res.Unchanged, card.SectionAuthorAsset)
		}
	}

	// Named books must be bound before the private declaration references them.
	if p.Worldbooks != nil {
		if err := pushNamedLorebooks(ctx, c, f, roleID, p.Worldbooks, opts, res); err != nil {
			return nil, err
		}

		if opts.Force || f.State.LocalHashes[card.SectionWorldbooks] != digests[card.SectionWorldbooks] {
			res.Changed = append(res.Changed, card.SectionWorldbooks)
		} else {
			res.Unchanged = append(res.Unchanged, card.SectionWorldbooks)
		}
		f.State.LocalHashes[card.SectionWorldbooks] = digests[card.SectionWorldbooks]
	}
	// card fields. A Chinese card can switch between zh-Hant and zh-Hans after
	// creation, so its language rides with the card fields and counts toward
	// their digest; other languages are fixed and never sent.
	cardFields, cardDigest := p.Card, OwnedDigest(f, digests, card.SectionCard)
	if lang, ok := switchableScript(f); ok || f.State.CardImageProvision != nil {
		if f.State.CardImageProvision != nil {
			lang = f.Manifest.Language
		}
		cardFields = make(map[string]any, len(p.Card)+1)
		for k, v := range p.Card {
			cardFields[k] = v
		}
		cardFields["language"] = lang
	}
	if opts.Force || f.State.LocalHashes[card.SectionCard] != cardDigest {
		var docResp struct {
			Document struct {
				Warnings     []string      `json:"warnings"`
				ModelNotices []modelNotice `json:"modelNotices"`
			} `json:"document"`
		}
		if err := c.OpenPost(ctx, "/role/"+roleID+"/document", map[string]any{"fields": cardFields}, &docResp); err != nil {
			return nil, fmt.Errorf("write card fields: %w", err)
		}
		res.noteModels(docResp.Document.ModelNotices)
		if len(docResp.Document.Warnings) > 0 {
			res.Warnings = append(res.Warnings, docResp.Document.Warnings...)
		}
		f.State.LocalHashes[card.SectionCard] = cardDigest
		res.Changed = append(res.Changed, card.SectionCard)
	} else {
		res.Unchanged = append(res.Unchanged, card.SectionCard)
	}
	// welcome
	if p.Welcome != nil {
		if changed(card.SectionWelcome) {
			welcome := ownedWelcome(p, remote)
			ok, err := welcomeAccepted(ctx, c, f, welcome, remote, roleID, func(asset card.RemoteAsset) bool {
				return asset.OpeningMode == "page" || strings.TrimSpace(asset.OpeningPage) != ""
			})
			if err != nil {
				return nil, err
			}
			if !ok {
				res.Skipped = append(res.Skipped, welcomeSkipped)
			} else {
				var saved struct {
					ModelNotices []modelNotice `json:"modelNotices"`
				}
				if err := c.OpenPatch(ctx, "/role/"+roleID+"/welcome", welcome, &saved); err != nil {
					return nil, fmt.Errorf("write opening: %w", err)
				}
				res.noteModels(saved.ModelNotices)
				f.State.LocalHashes[card.SectionWelcome] = digests[card.SectionWelcome]
				res.Changed = append(res.Changed, card.SectionWelcome)
			}
		} else {
			res.Unchanged = append(res.Unchanged, card.SectionWelcome)
		}
	}
	// variables: the whole definition is replaced; an empty variables.json removes it
	switch {
	case p.State != nil || p.StateRemoved:
		if !changed(card.SectionState) {
			res.Unchanged = append(res.Unchanged, card.SectionState)
			break
		}
		var err error
		if p.StateRemoved {
			err = c.OpenDelete(ctx, "/role/"+roleID+"/state", nil)
		} else {
			err = c.OpenPut(ctx, "/role/"+roleID+"/state", p.State, nil)
		}
		if err != nil {
			return nil, fmt.Errorf("write variables: %w", stateRejected(err, false))
		}
		f.State.LocalHashes[card.SectionState] = digests[card.SectionState]
		res.Changed = append(res.Changed, card.SectionState)
	}
	// lorebook
	if p.Worldbook != nil {
		if changed(card.SectionWorldbook) {
			if err := pushLorebook(ctx, c, f, roleID, p.Worldbook, opts, res); err != nil {
				return nil, err
			}
			f.State.LocalHashes[card.SectionWorldbook] = digests[card.SectionWorldbook]
			res.Changed = append(res.Changed, card.SectionWorldbook)
		} else {
			res.Unchanged = append(res.Unchanged, card.SectionWorldbook)
		}
	}

	if changed, err := saveGameAuthoring(ctx, c, f, roleID, opts); err != nil {
		return nil, err
	} else if changed {
		res.Changed = append(res.Changed, gameAssetHashKey)
	}

	if res.Changed == nil {
		res.Changed = []string{}
	}
	if res.Unchanged == nil {
		res.Unchanged = []string{}
	}
	if f.State.CardImageProvision != nil {
		if err := c.OpenPost(ctx, "/role/"+url.PathEscape(roleID)+"/provisionComplete", map[string]any{"roleName": f.Manifest.Name, "language": f.Manifest.Language, "visibility": "unlisted"}, nil); err != nil {
			return nil, fmt.Errorf("finish card creation: %w", err)
		}
		f.State.CardImageProvision = nil
		res.RoleVisibility = "unlisted"
	}
	if coverChanged {
		var saved struct {
			Author *bool `json:"coverAuthorSensitive"`
		}
		body := map[string]any{"roleId": roleID, "coverSensitive": *f.Manifest.CoverSensitive}
		if err := c.SiteDo(ctx, http.MethodPost, "/me/card-identities", body, &saved); err != nil {
			return nil, fmt.Errorf("save the sensitive cover setting: %w", err)
		}
		if saved.Author == nil || *saved.Author != *f.Manifest.CoverSensitive {
			return nil, errors.New("the site did not confirm the sensitive cover setting")
		}
		f.State.LocalHashes[coverFlagHashKey] = coverFlag
		res.Changed = append(res.Changed, coverFlagHashKey)
	}
	f.State.OwnedPushPending = false
	f.State.IgnoreLocalLorebook = false
	return res, f.SaveState()
}

const welcomeSkipped = card.SectionWelcome + " (welcome.md is empty; owned cards need an opening, opening choices or opening.html)"

// ownedWelcome is the opening section as an owned push sends it.
func ownedWelcome(p card.Payload, remote card.RemoteDetail) map[string]any {
	welcome := map[string]any{"roleWelcome": remote.RoleWelcome}
	for k, v := range p.Welcome {
		welcome[k] = v
	}
	return welcome
}

// welcomeAccepted: the provider takes this opening. A blank message needs an opening choice or an
// opening page. Missing local choices and page settings preserve the stored values, so those are
// read; opensOnPage judges the card's author settings as they are once this push has saved them.
func welcomeAccepted(ctx context.Context, c *api.Client, f *card.Folder, welcome map[string]any, remote card.RemoteDetail, roleID string, opensOnPage func(card.RemoteAsset) bool) (bool, error) {
	if welcome["roleWelcome"] != "" || playerSpeaksFirst(f, welcome) {
		return true, nil
	}
	if _, supplied := welcome["prologue"].([]string); !supplied {
		for _, choice := range remote.RolePrologue {
			if strings.TrimSpace(choice) != "" {
				return true, nil
			}
		}
	}
	var asset card.RemoteAsset
	if roleID != "" {
		err := c.OpenGet(ctx, "/role/author-asset", url.Values{"roleId": {roleID}}, &asset)
		if err != nil && !api.IsStatus(err, 404) {
			return false, fmt.Errorf("read opening settings before push: %w", err)
		}
	}
	return opensOnPage(asset), nil
}

// openingAfterSave is what the previewed save of the author settings leaves of how the card opens.
func openingAfterSave(asset card.RemoteAsset, f *card.Folder, res *PushResult) card.RemoteAsset {
	if slices.ContainsFunc(res.Cleared, func(x card.ClearedFile) bool { return x.File == card.OpeningFile }) {
		asset.OpeningPage = ""
	}
	switch {
	case res.OpeningModeReset:
		asset.OpeningMode = "greeting"
	case f.Rules != nil && f.Rules.OpeningMode != "":
		asset.OpeningMode = f.Rules.OpeningMode
	case asset.Version == 0 && f.Rules != nil && f.Rules.CardFormat == "fengyue": // the first save picks the mode by format
		asset.OpeningMode = "page"
	}
	return asset
}

type bindingsOutput struct {
	Bindings []struct {
		WorldbookID string  `json:"worldbookId"`
		ContextKey  *string `json:"contextKey"`
		MainRecall  *bool   `json:"mainRecall"`
		Name        string  `json:"name"`
	} `json:"bindings"`
}

// latestBinding returns the card's main Lorebook: the last binding without a
// contextKey. Named Lorebooks share the same list and are tracked separately.
func latestBinding(b bindingsOutput) (string, string, bool) {
	for i := len(b.Bindings) - 1; i >= 0; i-- {
		if k := b.Bindings[i].ContextKey; k != nil && *k != "" {
			continue
		}
		return b.Bindings[i].WorldbookID, b.Bindings[i].Name, true
	}
	return "", "", false
}

func checkOwnedBoundLorebook(ctx context.Context, c *api.Client, f *card.Folder, target, bookID string, sameCard bool, opts *PushOptions, res *PushResult) (string, error) {
	var bindings bindingsOutput
	if err := c.OpenGet(ctx, "/worldbook/bindings", url.Values{"roleId": {target}}, &bindings); err != nil {
		return "", err
	}
	opts.checkedBindings = true
	boundID, boundName, hasBound := latestBinding(bindings)
	createdUnbound := f.State.LorebookUpload != nil && f.State.LorebookUpload.CreatedUnbound && !hasBound
	if sameCard && bookID != "" && !createdUnbound && boundID != bookID {
		if !opts.Force {
			if !hasBound {
				return "", fmt.Errorf("card %s no longer has Lorebook %s bound on the server; run 'hearthroom card pull %s %s --force' to sync remote changes, or rerun push with --force to create and bind a new Lorebook without re-binding %s", target, bookID, target, f.Dir, bookID)
			}
			return "", fmt.Errorf("card %s is bound to Lorebook %s on the server, not %s recorded in local state; run 'hearthroom card pull %s %s --force' to fetch the bound Lorebook, or rerun push with --force to overwrite %s", target, boundID, bookID, target, f.Dir, boundID)
		}
		if !hasBound {
			res.Warnings = append(res.Warnings, fmt.Sprintf("card %s no longer has Lorebook %s bound on the server; --force creates and binds a new Lorebook instead of re-binding %s", target, bookID, bookID))
		} else {
			res.Warnings = append(res.Warnings, fmt.Sprintf("card %s bound Lorebook changed on the server (%s -> %s); --force overwrites %s instead of re-binding %s", target, bookID, boundID, boundID, bookID))
		}
		f.State.ResetLorebook()
		f.State.LorebookID = boundID
		f.State.LorebookName = boundName
		f.State.IgnoreLocalLorebook = true
		f.Lorebook.ID = boundID
		for i := range f.Lorebook.Entries {
			f.Lorebook.Entries[i].ID = ""
		}
		bookID = boundID
	} else if bookID == "" && hasBound {
		bookID = boundID
	}
	if hasBound && boundID == bookID {
		opts.remoteBookBound = true
		opts.remoteBookName = boundName
	}
	return bookID, nil
}

type worldbookDetailOutput struct {
	Name            string `json:"name"`
	Description     string `json:"description"`
	Format          string `json:"format"`
	Version         int32  `json:"version"`
	EntryContentMax int    `json:"entryContentMax"`
}

type entryListOutput struct {
	Entries []card.RemoteEntry `json:"entries"`
}

// pushLorebook writes the folder's Lorebook to the card's bound book,
// creating and binding one when none exists. Entries are matched by id when
// the folder knows them, otherwise by name. Only entries the CLI itself
// created or pulled (recorded in state) are ever deleted; entries written by
// other tools are left alone.
// switchableScript is the folder's language when it is one of the two Chinese
// scripts an owned card may switch between.
func switchableScript(f *card.Folder) (string, bool) {
	lang := f.Manifest.Language
	return lang, lang == "zh-Hant" || lang == "zh-Hans"
}

// StoredURLs is the asset URL map the last push built the card with: the
// served URL of every uploaded file plus each referenced directory's URL.
// Comparing local sections against the last push must build with this, not
// the file URLs alone.
func StoredURLs(f *card.Folder) map[string]string {
	return media.StoredURLs(f)
}

// OwnedDigest is the stored hash a section is compared with. For an owned
// Chinese card the card section also covers its language, so a script switch
// alone counts as a change (push sends it; status reports it).
func OwnedDigest(f *card.Folder, digests map[string]string, section string) string {
	d := digests[section]
	if lang, ok := switchableScript(f); ok && section == card.SectionCard && f.State.Target == "owned" {
		d += "|language=" + lang
	}
	return d
}

// playerSpeaksFirst: a card whose opening presentation is page, or that has opening
// choices or an opening page, lets the player speak first, so its opening may be empty.
// The provider applies the same rule; the author asset is pushed before the welcome.
func playerSpeaksFirst(f *card.Folder, welcome map[string]any) bool {
	if f.Rules != nil && f.Rules.OpeningMode == "page" {
		return true
	}
	if f.HasOpeningPage() {
		return true
	}
	prologue, _ := welcome["prologue"].([]string)
	for _, p := range prologue {
		if strings.TrimSpace(p) != "" {
			return true
		}
	}
	return false
}

// stateReasons says, per provider rejection reason, which file to fix.
var stateReasons = map[string]string{
	"convention":      card.VariablesFile + ": convention must be \"mvu\" or \"plain\"",
	"data":            card.VariablesFile + ": data must be a JSON object holding the starting values",
	"data_size":       card.VariablesFile + ": the values are larger than 16 KiB",
	"depth":           card.VariablesFile + ": the values are nested deeper than 8 levels",
	"keys":            card.VariablesFile + ": the values hold more than 400 keys",
	"string_size":     card.VariablesFile + ": a text value is larger than 2 KiB",
	"rules_text_size": card.VariableRulesFile + " is larger than 8 KiB",
	"rule_paths_size": card.VariablesFile + ": the rules attached to values are larger than 8 KiB",
	"rule_path":       card.VariablesFile + ": a rule does not match any value in data",
	"template_size":   card.PanelFile + " is larger than 32 KiB",
}

// stateRejected explains a provider rejection of the variables. A trial card
// names the section in the detail; the owned-card route rejects only variables.
func stateRejected(err error, trial bool) error {
	var ae *api.Error
	if !errors.As(err, &ae) || ae.Status != 400 {
		return err
	}
	detail, _ := ae.Detail.(map[string]any)
	if trial && detail["section"] != card.SectionState {
		return err
	}
	reason, _ := detail["reason"].(string)
	if hint, ok := stateReasons[reason]; ok {
		return fmt.Errorf("%w\nThe provider refused the card variables: %s. Run `hearthroom card check` to see the details.", err, hint)
	}
	return err
}
