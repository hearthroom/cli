---
slug: "review/updates/reject"
command: "hearthroom review updates reject"
short: "Reject the claimed update submission"
parent: "review/updates"
---

# hearthroom review updates reject

Reject the claimed update submission with at least one --reason. For a reopened review, supply --note as the explanation.

## Usage

```
hearthroom review updates reject <submissionId> [flags]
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

- [`hearthroom review updates`](/manual/review/updates/) — Review the Updates queue with a signed-in reviewer account
