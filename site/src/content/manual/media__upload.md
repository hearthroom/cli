---
slug: "media/upload"
command: "hearthroom media upload"
short: "Upload files to your media library or images to a card"
parent: "media"
---

# hearthroom media upload

Omit --role to upload reusable files and images for display rules (regex),
card text, CSS, Lorebook entries, or opening pages to your media library.

Use --role for an image you will save as the card's portrait/background,
landscape background, or share image. On providers that clean up unattached card
images, save it in one of those fields within 24 hours of upload completion.

## Usage

```
hearthroom media upload <file>... [flags]
```

## Options

```
      --path string   author-side relative path (single file), e.g. my-card/bg.png
      --role string   use card-only storage; unattached images can be removed after 24 hours (up to four concurrent uploads per account)
```

## Global options

```
      --api string          provider API base (default from config or https://api.arkolink.com)
      --config-dir string   config directory (default $HEARTHROOM_CONFIG_DIR or the user config dir)
      --json                machine-readable JSON output
      --site string         community site (default from config or https://sukisuki.ai)
```

## See also

- [`hearthroom media`](/manual/media/) — Manage your media library, upload card images and generate images
