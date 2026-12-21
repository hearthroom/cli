---
slug: "review/manual/approve"
command: "hearthroom review manual approve"
short: "Approve the claimed manual review submission"
parent: "review/manual"
---

# hearthroom review manual approve

Approve the claimed manual review submission. If the author submitted the card as a game, approving also lists the card in Games; use --not-game to publish the card without listing it.

## Usage

```
hearthroom review manual approve <submissionId> [flags]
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

- [`hearthroom review manual`](/manual/review/manual/) — Review submissions handed over for manual review
