---
slug: "component/remove"
command: "hearthroom component remove"
short: "Remove a component from the lock and remove its verified installed files"
parent: "component"
---

# hearthroom component remove

Remove a component from the lock and remove its verified installed files

## Usage

```
hearthroom component remove <id> [flags]
```

## Options

```
      --dir string    card folder (default ".")
      --no-manifest   do not update assets/manifest.json after removing the component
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
