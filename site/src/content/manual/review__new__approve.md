---
slug: "review/new/approve"
command: "hearthroom review new approve"
short: "Approve the claimed new card"
parent: "review/new"
---

# hearthroom review new approve

Approve the claimed new card. If the author submitted the card as a game, approving also lists the card in Games; use --not-game to publish the card without listing it.

## Usage

```
hearthroom review new approve <submissionId> [flags]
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

- [`hearthroom review new`](/manual/review/new/) — Review first submissions with a signed-in reviewer account
