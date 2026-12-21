---
slug: "review/updates/approve"
command: "hearthroom review updates approve"
short: "Approve the claimed update submission"
parent: "review/updates"
---

# hearthroom review updates approve

Approve the claimed update submission. If the author submitted the card as a game, approving also lists the card in Games; use --not-game to publish the card without listing it.

## Usage

```
hearthroom review updates approve <submissionId> [flags]
```

## Options

```
      --generation string   generation returned by claim
      --not-game string     publish the card but leave it out of Games; the reason is shown to the author
```

## Global options

```
      --api string          provider API base (default from config or https://api.arkolink.com)
      --config-dir string   config directory (default $HEARTHROOM_CONFIG_DIR or the user config dir)
      --json                machine-readable JSON output
      --site string         community site (default from config or https://sukisuki.ai)
```

## See also

- [`hearthroom review updates`](/manual/review/updates/) — Review the Updates queue with a signed-in reviewer account
