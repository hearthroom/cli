---
slug: "game/test"
command: "hearthroom game test"
short: "Replay commands and recorded tool calls in Node.js and print the state hash"
parent: "game"
---

# hearthroom game test

Replay commands and recorded tool calls in Node.js and print the state hash

## Usage

```
hearthroom game test [dir] [flags]
```

## Options

```
      --log string                JSON command array or object with seed and commands
      --replies string            JSON array of recorded valid tool calls
      --trace string              Write a new local comparison file with command names, event names and changed paths
      --trace-value stringArray   Also record a public numeric state field, e.g. /stats/score (repeatable)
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
