package sync

import (
	"context"
	"fmt"
	"strings"

	"github.com/hearthroom/cli/internal/api"
	"github.com/hearthroom/cli/internal/card"
	"github.com/hearthroom/cli/internal/component"
	"github.com/hearthroom/cli/internal/game"
	"github.com/hearthroom/cli/internal/media"
)

// Resolve all known asset blockers before provisioning a card, requesting
// staging tickets, signing URLs or writing a refreshed local manifest.
func prepareAssets(ctx context.Context, c *api.Client, f *card.Folder, opts *PushOptions, res *PushResult) error {
	for _, slot := range cardImageSlots(f) {
		if strings.HasPrefix(slot.path, "assets/") && media.EngineFormat(slot.path) != "" {
			return fmt.Errorf("%s is data. Use a supported image for %s", slot.path, slot.field)
		}
	}
	meta := &opts.game
	github := gitHubAssets(*meta)
	if err := meta.CheckReferences(f); err != nil {
		return err
	}
	if len(meta.Inventory)+len(meta.Promos)+len(meta.References) == 0 {
		if github {
			pin, err := game.ResolveHosting(ctx, component.NewGitHub(c.HTTP), *meta)
			if err != nil {
				return err
			}
			opts.gameHosting.GitHub = &pin
		}
		return nil
	}
	caps, err := media.Probe(ctx, c)
	if err != nil {
		return err
	}
	report, reuse, err := game.Plan(ctx, c, f, *meta, opts.SkipMedia, &caps)
	if err != nil {
		return err
	}
	res.AssetReport = report
	if opts.AssetReport != nil {
		opts.AssetReport(res.AssetReport)
	}
	for _, file := range meta.References {
		if _, ok := reuse[file.Path]; !ok {
			delete(f.State.Assets, file.Path)
		}
	}
	for _, file := range meta.LibraryFiles() {
		key := "game/" + file.Path
		if saved, ok := reuse[key]; ok {
			if f.State.GameAssets == nil {
				f.State.GameAssets = map[string]card.Asset{}
			}
			f.State.GameAssets[key] = saved
		} else {
			delete(f.State.GameAssets, key)
			opts.needGameUpload = true
		}
	}
	if len(meta.Inventory) == 0 && !github {
		return nil
	}
	if len(meta.Inventory) > 0 && f.Rules != nil {
		if _, err := injectManifest(f.Rules.Rules, meta.Manifest); err != nil {
			return err
		}
	}
	if github {
		pin, err := game.ResolveHosting(ctx, component.NewGitHub(c.HTTP), *meta)
		if err != nil {
			return err
		}
		opts.gameHosting.GitHub = &pin
	}
	return nil
}
