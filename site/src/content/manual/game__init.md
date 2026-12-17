---
slug: "game/init"
command: "hearthroom game init"
short: "Create a playable starter game card with pinned components and game tags"
parent: "game"
---

# hearthroom game init

Create a playable starter game card with pinned components and game tags

## Usage

```
hearthroom game init <dir> [flags]
```

## Options

```
      --engine string     game engine: dom, phaser, three or godot (default "dom")
      --hosting string    asset hosting: library or github (default "library")
      --language string   card content language (default "en")
      --ref string        GitHub ref to pin on push (default "main")
      --repo string       GitHub repository for GitHub hosting
      --root string       assets directory within the GitHub repository (default "assets")
      --template string   starter template (default "counter")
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
