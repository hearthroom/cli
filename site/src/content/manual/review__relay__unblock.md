---
slug: "review/relay/unblock"
command: "hearthroom review relay unblock"
short: "unblock a GitHub relay source or pinned commit"
parent: "review/relay"
---

# hearthroom review relay unblock

unblock a GitHub relay source or pinned commit

## Usage

```
hearthroom review relay unblock <owner/repo[@commit]> [flags]
```

## Options

```
      --generation string   generation returned by review relay show
      --reason string       reason recorded in the review
```

## Global options

```
      --api string          provider API base (default from config or https://api.arkolink.com)
      --config-dir string   config directory (default $HEARTHROOM_CONFIG_DIR or the user config dir)
      --json                machine-readable JSON output
      --site string         community site (default from config or https://sukisuki.ai)
```

## See also

- [`hearthroom review relay`](/manual/review/relay/) — Review GitHub relay source blocks
