---
slug: "workshop/delete"
command: "hearthroom workshop delete"
short: "Permanently delete your own workshop extension"
parent: "workshop"
---

# hearthroom workshop delete

Delete your extension and its draft. It disappears from discovery and cannot be restored.
Existing saves and players who already acquired the extension retain access.
Use workshop get to check the name, revision and published.version before confirming.
To keep the draft of your own DLC, use workshop unpublish.
For a private universal extension, check workshop get <workshopId> --universal,
then use --universal-revision with its revision and --confirm (requires chat.play).
Existing saves retain the entries. New saves will no longer inherit them.

## Usage

```
hearthroom workshop delete <workshopId> [flags]
```

## Options

```
      --confirm                     confirm permanent deletion of this extension
      --expected-revision int       draft revision from workshop get (required)
      --published-version int32     published.version from workshop get, or 0 if unpublished (required) (default -1)
      --universal-revision string   private revision from workshop get --universal (use instead of both version flags)
```

## Global options

```
      --api string          provider API base (default from config or https://api.arkolink.com)
      --config-dir string   config directory (default $HEARTHROOM_CONFIG_DIR or the user config dir)
      --json                machine-readable JSON output
      --site string         community site (default from config or https://sukisuki.ai)
```

## See also

- [`hearthroom workshop`](/manual/workshop/) — Create and edit workshop extensions, or publish your own author DLC
