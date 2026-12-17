---
slug: "game/check"
command: "hearthroom game check"
short: "Check a game's declaration, installed component files and promotion images"
parent: "game"
---

# hearthroom game check

Check a game's declaration, installed component files and promotion images

## Usage

```
hearthroom game check [dir] [flags]
```

## Options

```
      --offline             skip GitHub asset verification and automatic manifest cache restoration
      --source-dir string   optional local component source repository for restoring missing cached component manifests
```

## Global options

```
      --api string          provider API base (default from config or https://api.arkolink.com)
      --config-dir string   config directory (default $HEARTHROOM_CONFIG_DIR or the user config dir)
      --json                machine-readable JSON output
      --site string         community site (default from config or https://sukisuki.ai)
```

## See also

- [`hearthroom game`](/manual/game/) — Create, check, test and preview Hearthroom game cards
