---
slug: "review/manual"
command: "hearthroom review manual"
short: "Review submissions handed over for manual review"
parent: "review"
---

# hearthroom review manual

Review submissions handed over for manual review. Independently verify the handover concerns before making a decision. Claim a submission, review it, then use the returned generation to approve or reject it.

## Commands

- [`hearthroom review manual approve`](/manual/review/manual/approve/) — Approve the claimed manual review submission
- [`hearthroom review manual claim`](/manual/review/manual/claim/) — Claim a manual review submission and return its generation
- [`hearthroom review manual queue`](/manual/review/manual/queue/) — List pending submissions in the manual review queue
- [`hearthroom review manual reject`](/manual/review/manual/reject/) — Reject the claimed manual review submission
- [`hearthroom review manual show`](/manual/review/manual/show/) — Read a claimed manual review submission

## Global options

```
      --api string          provider API base (default from config or https://api.arkolink.com)
      --config-dir string   config directory (default $HEARTHROOM_CONFIG_DIR or the user config dir)
      --json                machine-readable JSON output
      --site string         community site (default from config or https://sukisuki.ai)
```

## See also

- [`hearthroom review`](/manual/review/) — Staff tools for card review (the server decides who may use them)
