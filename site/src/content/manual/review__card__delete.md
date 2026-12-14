---
slug: "review/card/delete"
command: "hearthroom review card delete"
short: "Hide a card from authors and players with a 30-day restore period"
parent: "review/card"
---

# hearthroom review card delete

Hide a card from authors and players with a 30-day restore period

## Usage

```
hearthroom review card delete <cardNumber> [flags]
```

## Options

```
      --operation-id string   stable UUID to reuse when retrying this request
      --reason string         required audit reason, also sent to the author
```

## Global options

```
      --api string          provider API base (default from config or https://api.arkolink.com)
      --config-dir string   config directory (default $HEARTHROOM_CONFIG_DIR or the user config dir)
      --json                machine-readable JSON output
      --site string         community site (default from config or https://sukisuki.ai)
```

## See also

- [`hearthroom review card`](/manual/review/card/) — Read the version of a card that is live now
