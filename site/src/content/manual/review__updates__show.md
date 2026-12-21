---
slug: "review/updates/show"
command: "hearthroom review updates show"
short: "Read a claimed update submission"
parent: "review/updates"
---

# hearthroom review updates show

Read a claimed update submission. Review what changed against the baseline version. Check whether the baseline was approved or rejected. Includes the diff state, baseline kind, summary, and changed content when available. The card field includes the pending update kind and changelog when provided by the server.

## Usage

```
hearthroom review updates show <submissionId>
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
