---
slug: "preset/check"
command: "hearthroom preset check"
short: "Check a prompt preset file offline"
parent: "preset"
---

# hearthroom preset check

Checks the file structure, suki_ fields, and platform slots. Arkolink checks compatibility again when you save.

## Usage

```
hearthroom preset check <file.json> [flags]
```

## Options

```
      --profile-id int   SillyTavern prompt order profile ID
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
