package sync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/hearthroom/cli/internal/api"
	"github.com/hearthroom/cli/internal/card"
	"github.com/hearthroom/cli/internal/media"
)

// PullOptions control a pull.
type PullOptions struct {
	// Download fetches referenced media into assets/ and rewrites references.
	Download bool
	// Force allows writing into a folder that already has a card.json.
	Force bool
}

// PullResult reports what was written.
type PullResult struct {
	RoleID     string   `json:"roleId"`
	Dir        string   `json:"dir"`
	Files      []string `json:"files"`
	Lorebook   string   `json:"lorebookId,omitempty"`
	Downloaded []string `json:"downloaded,omitempty"`
	Warnings   []string `json:"warnings,omitempty"`
}

// Pull reads an owned card into dir.
func Pull(ctx context.Context, c *api.Client, roleID, dir string, opts PullOptions) (*PullResult, error) {
	if _, err := os.Stat(filepath.Join(dir, card.ManifestFile)); err == nil && !opts.Force {
		return nil, fmt.Errorf("%s already contains a card; pass --force to overwrite its files", dir)
	}
	var d card.RemoteDetail
	if err := c.OpenGet(ctx, "/role/detail", url.Values{"roleId": {roleID}}, &d); err != nil {
		return nil, fmt.Errorf("read card: %w", err)
	}
	if d.RoleID == "" {
		d.RoleID = roleID
	}
	res := &PullResult{RoleID: roleID, Dir: dir}
	var cover struct {
		Author *bool `json:"coverAuthorSensitive"`
	}
	if c.Site != "" {
		if err := c.SiteDo(ctx, http.MethodGet, "/me/cards/"+url.PathEscape(roleID)+"/cover", nil, &cover); err != nil && !api.IsStatus(err, 404) && !api.IsStatus(err, 403) {
			res.Warnings = append(res.Warnings, "The cover setting could not be read: "+err.Error())
		}
	}

	var b bindingsOutput
	bookID, bookName := "", ""
	var bookDetail worldbookDetailOutput
	bookAbsent := false
	entriesRead := false
	var entries []card.RemoteEntry

	bindingsRead := false
	allBindings := bindingsOutput{}
	if err := c.OpenGet(ctx, "/worldbook/bindings", url.Values{"roleId": {roleID}}, &allBindings); err != nil {
		res.Warnings = append(res.Warnings, "Lorebook bindings could not be read: "+err.Error())
	} else {
		bindingsRead = true
		for _, binding := range allBindings.Bindings {
			if binding.ContextKey == nil || *binding.ContextKey == "" {
				b.Bindings = append(b.Bindings, binding)
			}
		}
		if len(b.Bindings) == 0 {
			bookAbsent = true
		} else {
			bookID, bookName, _ = latestBinding(b)
			if err := c.OpenGet(ctx, "/worldbook/detail", url.Values{"worldbookId": {bookID}}, &bookDetail); err != nil {
				if !api.IsStatus(err, 404) {
					res.Warnings = append(res.Warnings, "Lorebook detail could not be read: "+err.Error())
				}
			} else if bookDetail.Name != "" {
				bookName = bookDetail.Name
			}
			var el entryListOutput
			if err := c.OpenGet(ctx, "/worldbook/entry/list", url.Values{"worldbookId": {bookID}}, &el); err != nil {
				res.Warnings = append(res.Warnings, "Lorebook entries could not be read: "+err.Error())
			} else {
				entries = el.Entries
				entriesRead = true
			}
			if len(b.Bindings) > 1 {
				res.Warnings = append(res.Warnings, fmt.Sprintf("card has %d bound Lorebooks; only the latest bound Lorebook was pulled", len(b.Bindings)))
			}
		}
	}

	var asset *card.RemoteAsset
	assetRead := true
	var ra card.RemoteAsset
	if err := c.OpenGet(ctx, "/role/author-asset", url.Values{"roleId": {roleID}}, &ra); err != nil {
		if !api.IsStatus(err, 404) {
			assetRead = false
			res.Warnings = append(res.Warnings, "display rules could not be read: "+err.Error())
		}
	} else if ra.Status != "none" || len(ra.Rules) > 0 || ra.CardCSS != nil || ra.CardCSSDialect != nil || ra.OpeningPageBytes > 0 || presentJSON(ra.Game) || presentJSON(ra.ComponentLock) || presentJSON(ra.Hosting) {
		asset = &ra
	}
	keepOpening := false
	if asset != nil && strings.TrimSpace(ra.OpeningPage) == "" && ra.OpeningPageBytes > 0 {
		page, warning := readOpeningPage(ctx, c, ra)
		if warning != "" {
			res.Warnings = append(res.Warnings, warning)
			keepOpening = true
		} else {
			ra.OpeningPage = page
		}
	}

	f := card.FromRemote(dir, d, bookID, bookName, entries, asset)
	f.Manifest.CoverSensitive = cover.Author
	if cover.Author != nil {
		if f.State.LocalHashes == nil {
			f.State.LocalHashes = map[string]string{}
		}
		f.State.LocalHashes[coverFlagHashKey] = strconv.FormatBool(*cover.Author)
	}
	if f.Lorebook != nil {
		if bookDetail.Description != "" {
			f.Lorebook.Description = bookDetail.Description
		}
		if bookDetail.Format != "" {
			f.Lorebook.Format = bookDetail.Format
		}
		f.State.LorebookVersion = bookDetail.Version
		f.State.LorebookName = bookName
	}
	f.State.API = c.API
	// A kept local copy stands for the card's page only when there is one: otherwise removing a
	// file that never existed would clear the page on the next push.
	f.State.OpeningPageSent = f.OpeningPage != nil
	f.RecordAuthorFiles()
	if keepOpening {
		_, err := os.Stat(filepath.Join(dir, card.OpeningFile))
		f.State.OpeningPageSent = err == nil
	}
	stale, err := stalePullOpenings(f)
	if err != nil {
		return nil, err
	}

	contextStale, err := staleContextFiles(f)
	if err != nil {
		return nil, err
	}
	stale = append(stale, contextStale...)
	if bindingsRead {
		keep, err := pullNamedBooks(ctx, c, f, allBindings, res)
		if err != nil {
			return nil, err
		}
		filenames := map[string]bool{}
		for key := range keep {
			filenames[key+".json"] = true
		}
		bookStale, err := stalePrivateFiles(f.Dir, card.LorebooksDir, filenames)
		if err != nil {
			return nil, err
		}
		stale = append(stale, bookStale...)
	} else if old, err := card.Load(dir); err == nil {
		f.Lorebooks = old.Lorebooks
		f.State.Lorebooks = old.State.Lorebooks
	}
	// Keep the card's media folder: the one this folder already chose, else
	// the library folder its images are served from.
	if old, err := card.Load(dir); err == nil {
		f.Manifest.Media.Folder = old.Manifest.Media.Folder
		if cover.Author == nil && old.State.RoleID == d.RoleID && (old.State.API == "" || c.MatchesAPI(old.State.API)) {
			f.Manifest.CoverSensitive = old.Manifest.CoverSensitive
			if baseline := old.State.LocalHashes[coverFlagHashKey]; baseline != "" {
				if f.State.LocalHashes == nil {
					f.State.LocalHashes = map[string]string{}
				}
				f.State.LocalHashes[coverFlagHashKey] = baseline
			}
		}
		f.State.AssetFolder = old.State.AssetFolder
	}
	if f.State.AssetFolder == "" {
		if caps, err := media.Probe(ctx, c); err == nil && caps.LibraryPrefix != "" {
			for _, u := range []string{d.RoleAvatar, d.RoleBackground, d.RoleBackgroundLandscape, d.RoleShareImage} {
				if folder := media.FolderOf(caps.LibraryPrefix, u); folder != "" {
					f.State.AssetFolder = folder
					break
				}
			}
		}
	}
	res.Lorebook = bookID
	if err := pullGameAuthoring(ctx, c, f, asset, res); err != nil {
		return nil, err
	}

	if opts.Download {
		if err := os.MkdirAll(filepath.Join(dir, card.AssetsDir), 0o755); err != nil {
			return nil, err
		}
		urls := map[string]string{}
		images := map[string]card.Asset{}
		f.State.CardImages = map[string]card.Asset{}
		f.State.CardImagesRoleID = d.RoleID
		fetch := func(ref *string, fallback, slot string) {
			u := strings.TrimSpace(*ref)
			if u == "" || !strings.HasPrefix(u, "http") {
				return
			}
			if rel, ok := urls[u]; ok {
				*ref = rel
				f.State.CardImages[slot] = images[u]
				return
			}
			name, err := downloadImage(ctx, c, u, dir, fallback)
			if err != nil {
				res.Warnings = append(res.Warnings, fmt.Sprintf("download %s: %v", u, err))
				return
			}
			rel := card.AssetsDir + "/" + name
			digest, err := card.FileDigest(filepath.Join(dir, filepath.FromSlash(rel)))
			if err != nil {
				res.Warnings = append(res.Warnings, fmt.Sprintf("hash downloaded image %s: %v", name, err))
				return
			}
			scope := "legacy"
			if parsed, e := url.Parse(u); e == nil && strings.Contains(parsed.Path, "/card-media/"+d.RoleID+"/") {
				scope = "card"
			}
			saved := card.Asset{SHA256: digest, URL: u, StorageScope: scope}
			f.State.CardImages[slot] = saved
			images[u] = saved
			urls[u] = rel
			res.Downloaded = append(res.Downloaded, rel)
			*ref = rel
		}
		fetch(&f.Manifest.Media.Portrait, "portrait", "roleBackground")
		fetch(&f.Manifest.Media.Background, "background", "roleBackground")
		fetch(&f.Manifest.Media.BackgroundLandscape, "background-landscape", "roleBackgroundLandscape")
		fetch(&f.Manifest.Media.Share, "share", "roleShareImage")
	}

	if entriesRead {
		recordPulledLorebookHashes(f, bookDetail.EntryContentMax)
	}
	if hasWorldbookMarkdownSources(dir) {
		res.Warnings = append(res.Warnings, "worldbook/*.md source files were not updated by pull (only lorebook.json was updated); update worldbook/*.md before running 'hearthroom lorebook build' or local builds will overwrite pulled Lorebook changes")
	}

	if err := f.Save(); err != nil {
		return nil, err
	}
	res.Files = append(res.Files, card.ManifestFile, card.DefinitionFile, card.WelcomeFile)
	for _, raw := range f.Contexts {
		var context struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(raw, &context)
		res.Files = append(res.Files, card.ContextsDir+"/"+context.ID+".json", card.ContextsDir+"/"+context.ID+".preset.json")
	}
	if f.Intro != nil {
		res.Files = append(res.Files, card.IntroFile)
	} else {
		stale = append(stale, card.IntroFile)
	}
	if f.OpeningPage != nil {
		res.Files = append(res.Files, card.OpeningFile)
	} else if assetRead && !keepOpening {
		stale = append(stale, card.OpeningFile)
	}
	for _, o := range f.Alternates {
		res.Files = append(res.Files, o.File)
	}
	if f.CardCSS != nil {
		res.Files = append(res.Files, card.CardCSSFile)
	} else if assetRead {
		stale = append(stale, card.CardCSSFile)
	}
	if f.Lorebook != nil {
		res.Files = append(res.Files, card.LorebookFile)
	} else if bookAbsent {
		stale = append(stale, card.LorebookFile)
	}
	if f.Rules != nil {
		res.Files = append(res.Files, card.RulesFile)
	} else if assetRead {
		stale = append(stale, card.RulesFile)
	}
	// Variables come with the card detail. variables.md and panel.hbs belong to
	// variables.json: whatever the card does not have is removed with it.
	switch v := f.Variables; {
	case v != nil:
		res.Files = append(res.Files, card.VariablesFile)
		for _, side := range []struct{ name, text string }{{card.VariableRulesFile, v.Rules}, {card.PanelFile, v.Panel}} {
			if side.text != "" {
				res.Files = append(res.Files, side.name)
			} else {
				stale = append(stale, side.name)
			}
		}
	case d.State != nil:
		res.Warnings = append(res.Warnings, "the card's variables could not be read; "+card.VariablesFile+" was left as it was")
	default:
		stale = append(stale, card.VariablesFile, card.VariableRulesFile, card.PanelFile)
	}
	// A successful pull replaces managed content, including sections absent
	// remotely. Otherwise the next load and push would publish the old files.
	// Failed optional reads retain their existing warning and do not authorize
	// deleting a local section whose remote contents are unknown.
	for _, name := range stale {
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("remove obsolete %s: %w", name, err)
		}
	}
	return res, nil
}

// Only immediate .md files are alternate openings, matching card.Load. Keep
// unrelated files and subdirectories; never traverse a linked directory to
// remove files outside the card folder.
func stalePullOpenings(f *card.Folder) ([]string, error) {
	dir := filepath.Join(f.Dir, card.OpeningsDir)
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s must be a directory, not a file or symbolic link; pull into a new folder instead", card.OpeningsDir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	keep := make(map[string]bool, len(f.Alternates))
	for _, opening := range f.Alternates {
		keep[opening.File] = true
	}
	var stale []string
	for _, entry := range entries {
		name := card.OpeningsDir + "/" + entry.Name()
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".md") && !keep[name] {
			stale = append(stale, name)
		}
	}
	return stale, nil
}

func fileNameFor(rawURL, fallback string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return fallback
	}
	name := path.Base(u.Path)
	if name == "" || name == "." || name == "/" {
		return fallback
	}
	if unescaped, err := url.PathUnescape(name); err == nil {
		name = unescaped
	}
	return name
}

func download(ctx context.Context, c *api.Client, rawURL, dest string) error {
	body, _, err := c.Download(ctx, rawURL)
	if err != nil {
		return err
	}
	defer body.Close()
	tmp := dest + ".part"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, body); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, dest)
}

// ErrNoTarget is returned when a folder was never pushed.
var ErrNoTarget = errors.New("this folder has not been pushed yet; run `hearthroom card push` first")

// Card URLs are opaque and have no filename extension. Keep local image names
// readable and preserve the verified response MIME for later card uploads.
func downloadImage(ctx context.Context, c *api.Client, rawURL, dir, fallback string) (string, error) {
	body, contentType, err := c.Download(ctx, rawURL)
	if err != nil {
		return "", err
	}
	defer body.Close()
	name := fileNameFor(rawURL, fallback)
	if strings.ContainsAny(name, "/\\") || name == "." || name == ".." {
		name = fallback
	}
	if path.Ext(name) == "" {
		kind, _, _ := mime.ParseMediaType(contentType)
		extension := map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp", "image/svg+xml": ".svg"}[kind]
		if extension != "" {
			name = fallback + extension
		}
	}
	assets := filepath.Join(dir, card.AssetsDir)
	out, err := os.CreateTemp(assets, ".pulled-image-")
	if err != nil {
		return "", err
	}
	temp := out.Name()
	defer os.Remove(temp)
	_, copyErr := io.Copy(out, body)
	if err := errors.Join(copyErr, out.Chmod(0o644), out.Close()); err != nil {
		return "", err
	}
	sum, err := card.FileDigest(temp)
	if err != nil {
		return "", err
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 0; i < 100; i++ {
		candidate := name
		if i != 0 {
			candidate = fmt.Sprintf("%s-%d%s", base, i+1, ext)
		}
		dest := filepath.Join(assets, candidate)
		if err := os.Link(temp, dest); err == nil {
			return candidate, nil
		} else if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
		if info, err := os.Lstat(dest); err == nil && info.Mode().IsRegular() {
			if old, err := card.FileDigest(dest); err == nil && old == sum {
				return candidate, nil
			}
		}
	}
	return "", fmt.Errorf("no available image name for %s", name)
}

func recordPulledLorebookHashes(f *card.Folder, entryMax int) {
	if f.Lorebook == nil {
		return
	}
	built, err := f.Build(StoredURLs(f))
	if err != nil || built.Worldbook == nil {
		return
	}
	if d := built.Digests()[card.SectionWorldbook]; d != "" && f.State.Target == "owned" {
		if f.State.LocalHashes == nil {
			f.State.LocalHashes = map[string]string{}
		}
		f.State.LocalHashes[card.SectionWorldbook] = d
	}
	if len(f.Lorebook.Entries) == 0 {
		return
	}
	prepared, keys, _ := prepareEntries(f, built.Worldbook, entryMax)
	bodies, _ := prepared["entries"].([]map[string]any)
	hashes := map[string]string{}
	entryMap := map[string]string{}
	for i, body := range bodies {
		if i >= len(keys) {
			break
		}
		key := keys[i]
		prefix, suffix, ok := strings.Cut(key, ":")
		if !ok || suffix != "0" {
			continue
		}
		idx, err := strconv.Atoi(prefix)
		if err != nil || idx < 0 || idx >= len(f.Lorebook.Entries) {
			continue
		}
		id := f.Lorebook.Entries[idx].ID
		if id == "" {
			continue
		}
		hashes[id] = entryOpDigest(body)
		entryMap[key] = id
	}
	if len(hashes) > 0 {
		f.State.LorebookEntryHashes = hashes
		f.State.LorebookEntryMap = entryMap
	}
}

func hasWorldbookMarkdownSources(dir string) bool {
	root := filepath.Join(dir, "worldbook")
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() {
		return false
	}
	found := false
	_ = filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if strings.HasPrefix(e.Name(), "_") && p != root {
			if e.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found
}
