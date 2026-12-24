---
slug: "review/new/originality"
command: "hearthroom review new originality"
short: "List other authors' cards whose setting overlaps a claimed new card, with the overlapping text"
parent: "review/new"
---

# hearthroom review new originality

Lists the cards by other authors whose character setting overlaps this
submission's setting: overall similarity, then for each similar card its card
number, name, similarity (0 to 1), whether it entered review earlier, its status
(approved, pending or removed) and the overlapping passages quoted from this
submission (at most 4,000 characters in all; overlapChars is the full length).

Claim the submission first. Submissions claimed from the updates, manual and
entries queues work too. The output has the same fields as review originality,
which is for the automated reviewer. available is false when the setting is too
short to compare (too_short) or was not kept (no_snapshot). The author's own
cards are not listed.

## Usage

```
hearthroom review new originality <submissionId>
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
