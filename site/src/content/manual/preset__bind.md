---
slug: "preset/bind"
command: "hearthroom preset bind"
short: "Use a saved prompt preset for a card"
parent: "preset"
---

# hearthroom preset bind

Use a saved prompt preset for a card. Your choice applies to new turns in all your conversations with that card.

## Usage

```
hearthroom preset bind <preset-id> --role <role-id> [flags]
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
