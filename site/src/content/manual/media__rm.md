---
slug: "media/rm"
command: "hearthroom media rm"
short: "Delete files from your media library by id (see `media ls`)"
parent: "media"
---

# hearthroom media rm

Deletes library files by the id shown in "media ls". A deleted file cannot be
restored, and its URL stops working everywhere.

A file used by a public card, by a card in review, or set as one of a card's
images is never deleted. Update that card so it no longer uses the file, wait for
the review if there is one, then delete the file.

A file that only drafts, older versions or cards other people have already
played still use is listed with those cards; --yes deletes it. Scripts, data files
and fonts that no card names are listed too, because another file may load them.

Only cards on your own account are checked. Cards on other accounts and Workshop
extensions are not, so a file that is not listed may still be used there.

## Usage

```
hearthroom media rm <id>... [flags]
```

## Options

```
      --yes   also delete files that only drafts, older versions or already played cards use
```

## Global options

```
      --api string          provider API base (default from config or https://api.arkolink.com)
      --config-dir string   config directory (default $HEARTHROOM_CONFIG_DIR or the user config dir)
      --json                machine-readable JSON output
      --site string         community site (default from config or https://sukisuki.ai)
```

## See also

- [`hearthroom media`](/manual/media/) — Manage your media library, upload card images and generate images
