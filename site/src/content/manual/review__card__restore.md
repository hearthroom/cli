---
slug: "review/card/restore"
command: "hearthroom review card restore"
short: "Restore a card from reviewer deletion before it expires"
parent: "review/card"
---

# hearthroom review card restore

Restore a card from reviewer deletion before it expires

## Usage

```
hearthroom review card restore <cardNumber> [flags]
```

## Options

```
      --operation-id string   stable UUID to reuse when retrying this request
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
