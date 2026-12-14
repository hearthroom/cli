---
slug: "workshop/update"
command: "hearthroom workshop update"
short: "Replace your draft's editable content with a JSON file"
parent: "workshop"
---

# hearthroom workshop update

Replace all editable content in an extension draft (not a partial patch).
Start with "workshop get <workshopId> --json", edit that JSON, and pass the saved
revision with --expected-revision. Omit DLC package settings to preserve them.
Author DLC drafts accept up to 10,000 packages in lorePacks.
For author DLC, use card.entryContentMax from workshop get as the per-entry
Lorebook limit. If an entry is too long, the Provider returns entry_content_limit
with the applicable maximum in detail.max.
Player extensions must omit rules and opening (empty structures from get are safe).
DLC drafts may also carry contexts and their own card tools; contexts can name only
those tools. Player extensions omit both.
Use --file - to read from stdin. Local media paths are not uploaded or rewritten.

## Usage

```
hearthroom workshop update <workshopId> --file <draft.json> [flags]
```

## Options

```
      --context-root string     DLC folder containing contexts/ and private preset files; overrides contexts in --file
      --expected-revision int   require this draft revision before writing (required)
      --file string             complete editable draft JSON, or '-' for stdin (required)
      --operation-id string     stable intent token for retrying this update (required)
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
