---
slug: "component/restore"
command: "hearthroom component restore"
short: "Restore missing locked component files and cached manifests from pinned commits"
parent: "component"
---

# hearthroom component restore

Restores missing component files under assets/components/ and missing
cached component manifests under .hearthroom/component-manifests/ using the
commits and SHA-256 digests recorded in hearthroom.lock.json. Existing locally
modified files are never overwritten.

Pass --source-dir to restore offline from a local component source repository
(reads both the working tree and committed Git objects matching the lock).

## Usage

```
hearthroom component restore [dir] [flags]
```

## Options

```
      --no-manifest         do not update assets/manifest.json after restoring components
      --offline             do not contact GitHub (requires --source-dir when anything is missing)
      --source-dir string   optional local component source repository to read manifests and files from
```

## Global options

```
      --api string          provider API base (default from config or https://api.arkolink.com)
      --config-dir string   config directory (default $HEARTHROOM_CONFIG_DIR or the user config dir)
      --json                machine-readable JSON output
      --site string         community site (default from config or https://sukisuki.ai)
```

## See also

- [`hearthroom component`](/manual/component/) — Manage Hearthroom game components and sources
