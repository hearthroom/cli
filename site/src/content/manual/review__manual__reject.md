---
slug: "review/manual/reject"
command: "hearthroom review manual reject"
short: "Reject the claimed manual review submission"
parent: "review/manual"
---

# hearthroom review manual reject

Reject the claimed manual review submission with at least one --reason. For a reopened review, supply --note as the explanation.

## Usage

```
hearthroom review manual reject <submissionId> [flags]
```

## Options

```
      --generation string    generation returned by claim
      --note string          explanation visible to the author
      --reason stringArray   rejection reason code (repeatable)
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
