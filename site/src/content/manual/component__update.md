---
slug: "component/update"
command: "hearthroom component update"
short: "Update locked components from their original source repositories and sync game manifests"
parent: "component"
---

# hearthroom component update

Update locked components from their original source repositories and sync game manifests

## Usage

```
hearthroom component update [id] [flags]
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
