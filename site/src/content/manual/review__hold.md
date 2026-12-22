---
slug: "review/hold"
command: "hearthroom review hold"
short: "Put a claimed card on hold for discussion"
parent: "review"
---

# hearthroom review hold

Put a card you have claimed on hold. Nobody can approve or reject it until a
reviewer releases the hold. Holding returns your claim, so other reviewers can
claim the submission to read it. Reviewers see who placed the hold, when, and
the reason if you give one; the author does not.

After a timeout, repeat the command with the same generation. If the hold was
released in the meantime, the response reports "hold": null and the card is not
held again.

## Usage

```
hearthroom review hold <submissionId> [flags]
```

## Options

```
      --generation string   generation returned by claim
      --reason string       reason visible to reviewers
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
