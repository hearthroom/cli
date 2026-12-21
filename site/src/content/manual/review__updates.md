---
slug: "review/updates"
command: "hearthroom review updates"
short: "Review the Updates queue with a signed-in reviewer account"
parent: "review"
---

# hearthroom review updates

Review the Updates queue with a signed-in reviewer account. Review what changed against the baseline version. Check whether the baseline was approved or rejected. Claim a submission, review it, then use the returned generation to approve or reject it.

## Commands

- [`hearthroom review updates approve`](/manual/review/updates/approve/) — Approve the claimed update submission
- [`hearthroom review updates claim`](/manual/review/updates/claim/) — Claim a update submission and return its generation
- [`hearthroom review updates queue`](/manual/review/updates/queue/) — List pending submissions in the updates review queue
- [`hearthroom review updates reject`](/manual/review/updates/reject/) — Reject the claimed update submission
- [`hearthroom review updates show`](/manual/review/updates/show/) — Read a claimed update submission

## Global options

```
      --api string          provider API base (default from config or https://api.arkolink.com)
      --config-dir string   config directory (default $HEARTHROOM_CONFIG_DIR or the user config dir)
      --json                machine-readable JSON output
      --site string         community site (default from config or https://sukisuki.ai)
```

## See also

- [`hearthroom review`](/manual/review/) — Staff tools for card review (the server decides who may use them)
