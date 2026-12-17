---
slug: "component/search"
command: "hearthroom component search"
short: "Search game components and recipes by author wish, keywords, kind, engine, or source"
parent: "component"
---

# hearthroom component search

Search game components and recipes by author wish, keywords, kind, engine, or source

## Usage

```
hearthroom component search [query...] [flags]
```

## Options

```
      --engine string   game engine
      --kind string     component kind
      --lang string     language for titles and recipes (zh-Hant, zh-Hans, en, ja, ko)
      --limit int       number of entries to return (default 24)
      --offset int      number of entries to skip
      --source string   component source name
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
