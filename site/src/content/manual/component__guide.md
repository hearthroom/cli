---
slug: "component/guide"
command: "hearthroom component guide"
short: "Show which components to install, how to wire them, and live AGENTS.md examples"
parent: "component"
---

# hearthroom component guide

Returns a game recipe (which components to install, how they wire together)
plus each component's live AGENTS.md minimal example and rules, or prints one
component's AGENTS.md when given a component ID.

Examples:
  hearthroom component guide --list
  hearthroom component guide 海龜湯
  hearthroom component guide 狼人殺
  hearthroom component guide "打到怪要有震動"
  hearthroom component guide community/virtual-input
  hearthroom component guide official/game-core

## Usage

```
hearthroom component guide [idea-or-component...] [flags]
```

## Options

```
      --dir string          optional card folder to read installed AGENTS.md locally
      --lang string         language for recipe text (zh-Hant, en)
      --list                list all canonical game recipes
      --offline             skip catalog and GitHub network calls
      --source-dir string   optional local components repository to read AGENTS.md offline
```

## Global options

```
      --api string          provider API base (default from config or https://api.arkolink.com)
      --config-dir string   config directory (default $HEARTHROOM_CONFIG_DIR or the user config dir)
      --json                machine-readable JSON output
      --site string         community site (default from config or https://sukisuki.ai)
```

## See also

- [`hearthroom component`](/manual/component/) — Manage Hearthroom game components and sources
