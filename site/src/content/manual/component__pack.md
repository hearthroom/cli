---
slug: "component/pack"
command: "hearthroom component pack"
short: "Calculate component digests and generate the source index"
parent: "component"
---

# hearthroom component pack

Calculate component digests and generate the source index

## Usage

```
hearthroom component pack [source-dir] [flags]
```

## Options

```
      --base string     check that published versions are unchanged from this full Git commit
      --catalog         check curated dependencies against the platform catalog
      --check           check the existing digests and index without writing
      --repo string     GitHub repository for the join link (default: Git origin)
      --target string   apply the official or community submission rules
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
