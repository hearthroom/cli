---
slug: "card/pull"
command: "hearthroom card pull"
short: "Write one of your cards to a folder"
parent: "card"
---

# hearthroom card pull

Reads one of your cards from the provider into a folder, including its latest
bound Lorebook (written to lorebook.json) and display rules, and records the
remote Lorebook version and per-entry digests in .hearthroom/state.json.

If the folder also keeps worldbook/*.md source files, pull updates lorebook.json
only and warns before you run lorebook build so pulled changes are not overwritten.

## Usage

```
hearthroom card pull <roleId> [dir] [flags]
```

## Options

```
      --download   download referenced media into assets/
      --force      overwrite an existing card folder
```

## Global options

```
      --api string          provider API base (default from config or https://api.arkolink.com)
      --config-dir string   config directory (default $HEARTHROOM_CONFIG_DIR or the user config dir)
      --json                machine-readable JSON output
      --site string         community site (default from config or https://sukisuki.ai)
```

## See also

- [`hearthroom card`](/manual/card/) — Work with card folders: init, check, push, validate, render, preview, pull, import, list, rate, submit, withdraw
