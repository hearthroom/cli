package sync

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/hearthroom/cli/internal/api"
	"github.com/hearthroom/cli/internal/card"
	"github.com/hearthroom/cli/internal/media"
)

type cardImageSlot struct{ field, path string }

func cardImageSlots(f *card.Folder) []cardImageSlot {
	portrait := f.Manifest.Media.Background
	if portrait == "" {
		portrait = f.Manifest.Media.Portrait
	}
	return []cardImageSlot{
		{"roleBackground", portrait},
		{"roleBackgroundLandscape", f.Manifest.Media.BackgroundLandscape},
		{"roleShareImage", f.Manifest.Media.Share},
	}
}

// Remote URLs and empty slots are handled directly by Folder.Build.
func (s cardImageSlot) localPath(dir string) (string, error) {
	if !strings.HasPrefix(s.path, "assets/") {
		return "", nil
	}
	clean := filepath.ToSlash(filepath.Clean(s.path))
	if !strings.HasPrefix(clean, "assets/") {
		return "", fmt.Errorf("card image %s must stay inside assets/", s.path)
	}
	return filepath.Join(dir, filepath.FromSlash(clean)), nil
}

// Trial cards apply these fields separately from the main document.
func trialImageFields(fields map[string]any) map[string]any {
	images := map[string]any{}
	for _, k := range []string{"roleAvatar", "roleBackground", "roleBackgroundLandscape", "roleShareImage"} {
		if v, ok := fields[k]; ok {
			images[k] = v
		}
	}
	return images
}

// ApplySavedCardImages replays push's card-only overrides after text rewriting.
// It returns false if pictures have changed or still need to be applied.
func ApplySavedCardImages(f *card.Folder, fields map[string]any) bool {
	for _, slot := range cardImageSlots(f) {
		local, err := slot.localPath(f.Dir)
		if err != nil {
			return false
		}
		if local == "" {
			continue
		}
		saved := f.State.CardImages[slot.field]
		if saved.URL != "" && f.State.CardImagesRoleID != f.State.RoleID {
			return false
		}
		if saved.URL == "" {
			// Older folders and --skip-media can use a library copy.
			saved = f.State.Assets[slot.path]
		}
		digest, err := card.FileDigest(local)
		if err != nil || saved.URL == "" || digest != saved.SHA256 {
			return false
		}
		fields[slot.field] = saved.URL
		if slot.field == "roleBackground" {
			fields["roleAvatar"] = saved.URL
		}
	}
	// Older folders may not track a separate media digest.
	if last := f.State.LocalHashes["media"]; f.State.Target == "trial" && last != "" {
		images := trialImageFields(fields)
		return len(images) == 0 || last == card.Digest(images)
	}
	return true
}

// Card slot URLs are separate from text-path rewriting. A file used in both
// places deliberately has a card copy and a named personal-library copy.
func syncCardImages(ctx context.Context, c *api.Client, f *card.Folder, roleID string, opts PushOptions) (map[string]string, []media.Outcome, error) {
	out := map[string]string{}
	var outcomes []media.Outcome
	if f.State.CardImagesRoleID != roleID || !c.MatchesAPI(f.State.API) {
		f.State.CardImages = map[string]card.Asset{}
	}
	if f.State.CardImages == nil {
		f.State.CardImages = map[string]card.Asset{}
	}
	byDigest := map[string]card.Asset{}
	for _, slot := range cardImageSlots(f) {
		local, err := slot.localPath(f.Dir)
		if err != nil {
			return nil, nil, err
		}
		if local == "" {
			continue
		}
		if opts.SkipMedia {
			saved := f.State.CardImages[slot.field]
			if saved.URL != "" {
				out[slot.field] = saved.URL
			} else if old := f.State.Assets[slot.path]; old.URL != "" {
				out[slot.field] = old.URL
			} else {
				return nil, nil, fmt.Errorf("card image %s has not been uploaded; run push without --skip-media", slot.path)
			}
			continue
		}
		digest, err := card.FileDigest(local)
		if err != nil {
			return nil, nil, err
		}
		saved := f.State.CardImages[slot.field]
		if saved.SHA256 == digest && saved.URL != "" {
			out[slot.field] = saved.URL
			byDigest[digest] = saved
			outcomes = append(outcomes, media.Outcome{Path: slot.path, URL: saved.URL})
			continue
		}
		if saved, ok := byDigest[digest]; ok {
			out[slot.field] = saved.URL
			f.State.CardImages[slot.field] = saved
			continue
		}
		if opts.DryRun {
			outcomes = append(outcomes, media.Outcome{Path: slot.path, Uploaded: true})
			continue
		}
		if roleID == "" {
			return nil, nil, fmt.Errorf("card image %s needs a card identity before upload", slot.path)
		}
		image, err := media.Upload(ctx, c, local, "", roleID)
		if err != nil {
			return nil, nil, fmt.Errorf("upload card image %s: %w", slot.path, err)
		}
		saved = card.Asset{SHA256: digest, URL: image.ImageURL, ID: fmt.Sprint(image.ImageID), StorageScope: "card"}
		f.State.CardImages[slot.field] = saved
		f.State.CardImagesRoleID = roleID
		f.State.API = c.API
		byDigest[digest] = saved
		out[slot.field] = saved.URL
		outcomes = append(outcomes, media.Outcome{Path: slot.path, URL: saved.URL, Uploaded: true})
		if err = f.SaveState(); err != nil {
			return nil, nil, err
		}
	}
	if value, ok := out["roleBackground"]; ok {
		out["roleAvatar"] = value
	}
	return out, outcomes, nil
}
