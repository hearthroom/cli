---
slug: "card/view"
command: "hearthroom card view"
short: "Show a community card"
parent: "card"
---

# hearthroom card view

Show a community card and its public card statistics when available:
the retention rate, setting length, Lorebook entries and display rules.
JSON output includes the server's qualitySignal without changing its fields.

## Usage

```
hearthroom card view <id>
```

## Global options

```
      --api string          provider API base (default from config or https://api.arkolink.com)
      --config-dir string   config directory (default $HEARTHROOM_CONFIG_DIR or the user config dir)
      --json                machine-readable JSON output
      --site string         community site (default from config or https://sukisuki.ai)
```

## See also

- [`hearthroom card`](/manual/card/) — Work with card folders: init, check, push, validate, render, preview, pull, import, list, rate, submit, withdraw
