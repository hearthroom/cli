---
slug: "review/new/reject"
command: "hearthroom review new reject"
short: "Reject the claimed new card"
parent: "review/new"
---

# hearthroom review new reject

Reject the claimed new card

## Usage

```
hearthroom review new reject <submissionId> [flags]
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

- [`hearthroom review new`](/manual/review/new/) — Review first submissions with a signed-in reviewer account
