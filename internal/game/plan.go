package game

import (
	"context"
	"errors"
	"path"
	"path/filepath"
	"strings"

	"github.com/hearthroom/cli/internal/api"
	"github.com/hearthroom/cli/internal/card"
	"github.com/hearthroom/cli/internal/check"
	"github.com/hearthroom/cli/internal/component"
	"github.com/hearthroom/cli/internal/media"
)

func GamePath(name, digest string) string {
	return "game-assets/" + digest + strings.ToLower(path.Ext(name))
}

// CheckReferences catches ignored or missing dependencies and accounts for
// files used by card text, which are uploaded separately at named paths.
func (meta *Authoring) CheckReferences(f *card.Folder) error {
	present, missing := f.LibraryAssetRefs()
	var issues []media.FileCheck
	for _, name := range missing {
		if meta.Manifest.Version != 0 || media.EngineFormat(name) != "" {
			issues = append(issues, media.FileCheck{Path: name, Group: "reference", Problem: errors.New("missing file. Restore it or correct the reference")})
		}
	}
	included := map[string]media.FileCheck{}
	engineBundle := false
	for _, file := range meta.Inventory {
		included[file.Path] = file
		engineBundle = engineBundle || media.EngineFormat(file.Path) != ""
	}
	meta.References = nil
	for _, name := range present {
		engine := media.EngineFormat(name) != ""
		if !engine && !engineBundle {
			continue
		}
		file, ok := included[name]
		if !ok && meta.Manifest.Version != 0 {
			issues = append(issues, media.FileCheck{Path: name, Group: "reference", Problem: errors.New("ignored file. Move it to a visible directory under assets/ and refresh the manifest")})
			continue
		}
		if meta.Hosting != nil && meta.Hosting.Assets == "github" {
			continue
		}
		if !ok {
			file = media.InspectPath(filepath.Join(f.Dir, filepath.FromSlash(name)), name, "reference")
		}
		file.Group = "reference"
		meta.References = append(meta.References, file)
	}
	_, err := media.Report(issues, nil, 0, false)
	return err
}

// LibraryFiles includes promotion images even when runtime files use GitHub.
func (meta Authoring) LibraryFiles() []media.FileCheck {
	if meta.Hosting != nil && meta.Hosting.Assets == "github" {
		return meta.Promos
	}
	return append(meta.Inventory[:len(meta.Inventory):len(meta.Inventory)], meta.Promos...)
}

// Plan checks the exact files the sandbox bundle will use. No provider means
// a local-only check, never permission to upload.
func Plan(ctx context.Context, c *api.Client, f *card.Folder, meta Authoring, skip bool, caps *media.Capabilities) (string, map[string]card.Asset, error) {
	github := meta.Hosting != nil && meta.Hosting.Assets == "github"
	files := append([]media.FileCheck(nil), meta.Inventory...)
	files = append(files, meta.Promos...)
	origins := check.ContractFacts().Scripts.AssetsLibrary.Origins
	var required int64
	seen := map[string]bool{}
	reuse := map[string]card.Asset{}
	// A prior receipt for any alias can satisfy all copies of one object.
	confirmed := map[string]card.Asset{}
	if caps != nil {
		for _, file := range meta.LibraryFiles() {
			remote := GamePath(file.Path, file.SHA256)
			prior := f.State.GameAssets["game/"+file.Path]
			if file.Problem == nil && confirmed[remote].URL == "" && prior.URL != "" && prior.SHA256 == file.SHA256 && caps.Confirm(ctx, c, remote, prior.URL, file, origins) {
				confirmed[remote] = prior
			}
		}
	}
	for i := range files {
		file := &files[i]
		if file.Problem != nil {
			continue
		}
		if github && i < len(meta.Inventory) {
			if caps != nil {
				file.CheckWrite(*caps, false)
			}
			continue
		}
		key := "game/" + file.Path
		remote := GamePath(file.Path, file.SHA256)
		if prior, ok := confirmed[remote]; ok {
			reuse[key] = prior
			continue
		}
		if skip {
			file.Problem = errors.New("no verified library copy. Rerun without --skip-media")
			continue
		}
		if caps != nil {
			file.CheckWrite(*caps, false)
		}
		if !seen[remote] {
			required += file.Bytes
			seen[remote] = true
		}
	}
	for _, file := range meta.References {
		if file.Problem == nil {
			prev := f.State.Assets[file.Path]
			remote := prev.FileName
			if caps != nil && caps.RelativePaths {
				folder, _, _ := media.Folder(f)
				remote, file.Problem = media.LibraryPath(folder, file.Path)
				if file.Problem != nil {
					files = append(files, file)
					continue
				}
			}
			if caps != nil && prev.SHA256 == file.SHA256 && caps.Confirm(ctx, c, remote, prev.URL, file, origins) {
				reuse[file.Path] = prev
			} else if skip {
				file.Problem = errors.New("no verified library copy. Rerun without --skip-media")
			} else {
				if caps != nil {
					file.CheckWrite(*caps, false)
				}
				required += file.Bytes
			}
		}
		files = append(files, file)
	}
	report, err := media.Report(files, caps, required, !github)
	return report, reuse, err
}

// ResolveHosting verifies the saved commit first. A changed export needs a
// freshly resolved ref and a complete byte-for-byte comparison before signing.
func ResolveHosting(ctx context.Context, gh component.GitHub, meta Authoring) (component.GitHubHosting, error) {
	config := *meta.Hosting.GitHub
	if old := meta.Lock.Hosting.GitHub; old != nil && strings.EqualFold(old.Repo, config.Repo) && old.Ref == config.Ref && old.Root == config.Root {
		config.Commit = old.Commit
	}
	pin, err := VerifyGitHub(ctx, gh, meta.Manifest, config)
	if err != nil && config.Commit != "" {
		config.Commit = ""
		return VerifyGitHub(ctx, gh, meta.Manifest, config)
	}
	return pin, err
}
