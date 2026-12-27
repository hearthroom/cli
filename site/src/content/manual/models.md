---
slug: "models"
command: "hearthroom models"
short: "List models the provider offers"
parent: "hearthroom"
---

# hearthroom models

List models the provider offers. A tilde (~) marks an estimate in credits per turn.
Actual charges can be higher or lower depending on usage. If the provider
only gives a range without a typical cost, the estimate is unavailable.
Use --json for the original catalog, including any pricing ranges.
Use --author for model IDs and series without prices or lanes.

## Usage

```
hearthroom models [flags]
```

## Options

```
      --author   list model IDs and series valid for card/context model.prefer (omits lanes)
```

## Global options

```
      --api string          provider API base (default from config or https://api.arkolink.com)
      --config-dir string   config directory (default $HEARTHROOM_CONFIG_DIR or the user config dir)
      --json                machine-readable JSON output
      --site string         community site (default from config or https://sukisuki.ai)
```

## See also

- [`hearthroom`](/manual/hearthroom/) — Write, push, validate and import character cards for Hearthroom
