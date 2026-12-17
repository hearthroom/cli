---
slug: "component"
command: "hearthroom component"
short: "Manage Hearthroom game components and sources"
parent: "hearthroom"
---

# hearthroom component

Manage Hearthroom game components and sources

## Commands

- [`hearthroom component add`](/manual/component/add/) — Install a published component at a pinned version and sync game manifests
- [`hearthroom component guide`](/manual/component/guide/) — Show which components to install, how to wire them, and live AGENTS.md examples
- [`hearthroom component lock`](/manual/component/lock/) — Print the verified card lock
- [`hearthroom component ls`](/manual/component/ls/) — List the components recorded in the card lock
- [`hearthroom component pack`](/manual/component/pack/) — Calculate component digests and generate the source index
- [`hearthroom component remove`](/manual/component/remove/) — Remove a component from the lock and remove its verified installed files
- [`hearthroom component restore`](/manual/component/restore/) — Restore missing locked component files and cached manifests from pinned commits
- [`hearthroom component search`](/manual/component/search/) — Search game components and recipes by author wish, keywords, kind, engine, or source
- [`hearthroom component show`](/manual/component/show/) — Show a published component manifest and its pinned source
- [`hearthroom component source`](/manual/component/source/) — Manage component sources saved to your account
- [`hearthroom component submit`](/manual/component/submit/) — Run the source checks and prepare a link to submit a pull request
- [`hearthroom component update`](/manual/component/update/) — Update locked components from their original source repositories and sync game manifests
- [`hearthroom component verify`](/manual/component/verify/) — Verify installed files against the lock without a network call

## Global options

```
      --api string          provider API base (default from config or https://api.arkolink.com)
      --config-dir string   config directory (default $HEARTHROOM_CONFIG_DIR or the user config dir)
      --json                machine-readable JSON output
      --site string         community site (default from config or https://sukisuki.ai)
```

## See also

- [`hearthroom`](/manual/hearthroom/) — Write, push, validate and import character cards for Hearthroom
