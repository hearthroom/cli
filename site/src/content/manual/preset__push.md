---
slug: "preset/push"
command: "hearthroom preset push"
short: "Create or update a prompt preset"
parent: "preset"
---

# hearthroom preset push

Create a private preset from a SillyTavern file or a Hearthroom document.
SillyTavern files use the web import flow, including suki_ fields and slots.
To update a preset, pull it with --format hearthroom and use the version you
started editing. When a preset is already public, a successful push
updates the content that others can use or see according to its sharing settings.

## Usage

```
hearthroom preset push <file.json> (--create --title <name> | --id <id> --expected-version <n>) [flags]
```

## Options

```
      --create                 create a private preset
      --expected-version int   version of the preset when you started editing
      --id string              preset ID to update
      --operation-id string    resume a save whose outcome could not be confirmed
      --profile-id int         SillyTavern prompt order profile ID for import
      --title string           name of the new preset or replacement name for an update
```

## Global options

```
      --api string          provider API base (default from config or https://api.arkolink.com)
      --config-dir string   config directory (default $HEARTHROOM_CONFIG_DIR or the user config dir)
      --json                machine-readable JSON output
      --site string         community site (default from config or https://sukisuki.ai)
```

## See also

- [`hearthroom preset`](/manual/preset/) — Check and manage your prompt presets
