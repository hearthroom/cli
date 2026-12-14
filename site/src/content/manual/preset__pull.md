---
slug: "preset/pull"
command: "hearthroom preset pull"
short: "Export one of your prompt presets"
parent: "preset"
---

# hearthroom preset pull

Exports the current content. Use --format hearthroom to keep the saved selection for editing and pushing it again.

## Usage

```
hearthroom preset pull <id> --out <file.json> [flags]
```

## Options

```
      --format string   st for SillyTavern, or hearthroom for editing (default "st")
      --out string      create a new private output file
```

## Global options

```
      --api string          provider API base (default from config or https://api.arkolink.com)
      --config-dir string   config directory (default $HEARTHROOM_CONFIG_DIR or the user config dir)
      --json                machine-readable JSON output
      --site string         community site (default from config or https://sukisuki.ai)
```

## See also

- [`hearthroom preset`](/manual/preset/) — Check and manage your prompt presets
