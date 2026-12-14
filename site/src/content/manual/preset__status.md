---
slug: "preset/status"
command: "hearthroom preset status"
short: "Show the prompt preset a card will use"
parent: "preset"
---

# hearthroom preset status

Show the prompt preset a card will use. Your choice applies to new turns in all your conversations with that card.

## Usage

```
hearthroom preset status --role <role-id> [flags]
```

## Options

```
      --role string   card ID (UUID)
```

## Global options

```
      --api string          provider API base (default from config or https://api.arkolink.com)
      --config-dir string   config directory (default $HEARTHROOM_CONFIG_DIR or the user config dir)
      --json                machine-readable JSON output
      --site string         community site (default from config or https://sukisuki.ai)
```

## See also

- [`hearthroom preset`](/manual/preset/) — Check and manage your prompt presets
