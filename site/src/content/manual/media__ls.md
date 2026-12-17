---
slug: "media/ls"
command: "hearthroom media ls"
short: "List files in your media library"
parent: "media"
---

# hearthroom media ls

List files in your media library

## Usage

```
hearthroom media ls [flags]
```

## Options

```
      --kind string    image, video, audio, font, code (JS, WASM), data (JSON, PCK) or all (default "all")
      --limit int      entries per page (default 50)
      --page int       page number (default 1)
      --q string       file name substring
      --scope string   role, folder or unfiled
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
