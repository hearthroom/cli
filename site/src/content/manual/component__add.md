---
slug: "component/add"
command: "hearthroom component add"
short: "Install a published component at a pinned version and sync game manifests"
parent: "component"
---

# hearthroom component add

Install a published component at a pinned version and sync game manifests

## Usage

```
hearthroom component add <id[@version]> [flags]
```

## Options

```
      --accept-save-format   continue when a component changes the format of players' saves
      --dir string           card folder (default ".")
      --no-manifest          do not update assets/manifest.json after changing components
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
