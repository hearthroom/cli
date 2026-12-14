---
slug: "review/new/handover"
command: "hearthroom review new handover"
short: "Send a claimed new card to manual review"
parent: "review/new"
---

# hearthroom review new handover

Send a claimed new card to manual review

## Usage

```
hearthroom review new handover <submissionId> [flags]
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

- [`hearthroom review new`](/manual/review/new/) — Review first submissions with a signed-in reviewer account
