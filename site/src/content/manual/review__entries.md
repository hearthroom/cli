---
slug: "review/entries"
command: "hearthroom review entries"
short: "Review contest and event submissions"
parent: "review"
---

# hearthroom review entries

Review contest and event submissions. Apply both the new-card review standards and the requirements for this contest or event. Claim a submission, review it, then use the returned generation to approve or reject it.

## Commands

- [`hearthroom review entries approve`](/manual/review/entries/approve/) — Approve the claimed event submission
- [`hearthroom review entries claim`](/manual/review/entries/claim/) — Claim a event submission and return its generation
- [`hearthroom review entries queue`](/manual/review/entries/queue/) — List pending submissions in the entries review queue
- [`hearthroom review entries reject`](/manual/review/entries/reject/) — Reject the claimed event submission
- [`hearthroom review entries show`](/manual/review/entries/show/) — Read a claimed event submission

## Global options

```
      --api string          provider API base (default from config or https://api.arkolink.com)
      --config-dir string   config directory (default $HEARTHROOM_CONFIG_DIR or the user config dir)
      --json                machine-readable JSON output
      --site string         community site (default from config or https://sukisuki.ai)
```

## See also

- [`hearthroom review`](/manual/review/) — Staff tools for card review (the server decides who may use them)
