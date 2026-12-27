---
slug: "game/compare"
command: "hearthroom game compare"
short: "Find the first difference between two local traces without running a card"
parent: "game"
---

# hearthroom game compare

Find the first difference between two local traces without running a card

## Usage

```
hearthroom game compare before.json after.json
```

## Examples

```
hearthroom game test my-game --log moves.json --trace before.json
  # Edit the rules, then run the same log again.
  hearthroom game test my-game --log moves.json --trace after.json
  hearthroom game compare before.json after.json --json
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
