---
slug: "review/unhold"
command: "hearthroom review unhold"
short: "Release a hold, including one placed by another reviewer"
parent: "review"
---

# hearthroom review unhold

Release the hold on a card. Any reviewer can release any hold without claiming
the submission first. Releasing another reviewer's hold needs --reason; that
reviewer is notified and sees it. If another reviewer put your own card on hold,
someone else has to release it.

--held-at names the hold you are releasing: pass hold.at from the queue or from
show. If that hold was already released, or the card was held again, nothing
changes and the error includes the current hold.

## Usage

```
hearthroom review unhold <submissionId> [flags]
```

## Options

```
      --held-at int     hold.at of the hold to release
      --reason string   reason; required for another reviewer's hold
```

## Global options

```
      --api string          provider API base (default from config or https://api.arkolink.com)
      --config-dir string   config directory (default $HEARTHROOM_CONFIG_DIR or the user config dir)
      --json                machine-readable JSON output
      --site string         community site (default from config or https://sukisuki.ai)
```

## See also

- [`hearthroom review`](/manual/review/) — Staff tools for card review (the server decides who may use them)
