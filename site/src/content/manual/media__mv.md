---
slug: "media/mv"
command: "hearthroom media mv"
short: "Rename or move a folder or file in your media library"
parent: "media"
---

# hearthroom media mv

Renames a folder (and everything below it) or a file. A file's URL is its
path, so moving it changes the URL and the old URL stops working.

Without --yes this only shows what would move and which of your cards still
use the old URLs. A public card stops loading the files as soon as they move,
and only moving them back restores it, so publish a version that uses other
files first. Then run again with --yes.

<from> is a folder ("my-card", "my-card/art") or a file path
("my-card/art/bg.webp") as "media ls" shows it; <to> is the new full path.

## Usage

```
hearthroom media mv <from> <to> [flags]
```

## Options

```
      --yes   move now, even if cards still mention the old URLs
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
