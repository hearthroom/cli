---
slug: "review/new"
command: "hearthroom review new"
short: "Review first submissions with a signed-in reviewer account"
parent: "review"
---

# hearthroom review new

Review first submissions with a signed-in reviewer account. Apply the new-card review standards. For a resubmission, check the previous rejection reasons. Claim a submission, review it, then use the returned generation to approve or reject it. Use originality to see text it shares with other authors' cards, and handover to send it to the manual review queue.

## Commands

- [`hearthroom review new approve`](/manual/review/new/approve/) — Approve the claimed new card
- [`hearthroom review new claim`](/manual/review/new/claim/) — Claim a new card and return its generation
- [`hearthroom review new handover`](/manual/review/new/handover/) — Send a claimed new card to manual review
- [`hearthroom review new originality`](/manual/review/new/originality/) — List other authors' cards whose setting overlaps a claimed new card, with the overlapping text
- [`hearthroom review new queue`](/manual/review/new/queue/) — List pending submissions in the new review queue
- [`hearthroom review new reject`](/manual/review/new/reject/) — Reject the claimed new card
- [`hearthroom review new show`](/manual/review/new/show/) — Read a claimed new card

## Global options

```
      --api string          provider API base (default from config or https://api.arkolink.com)
      --config-dir string   config directory (default $HEARTHROOM_CONFIG_DIR or the user config dir)
      --json                machine-readable JSON output
      --site string         community site (default from config or https://sukisuki.ai)
```

## See also

- [`hearthroom review`](/manual/review/) — Staff tools for card review (the server decides who may use them)
