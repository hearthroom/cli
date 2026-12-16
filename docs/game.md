# Game cards with Hearthroom CLI

Use a sandbox card for game authoring. Start with the counter template, then edit the game definition and the reviewer instructions.

```sh
hearthroom game init my-game --engine dom
hearthroom media manifest my-game
hearthroom game check my-game
hearthroom card push my-game
```

The starter includes a local game definition, a launch rule, a context preset and a card tool. The sample plays through local commands. Connecting a model call to the context is an author step.

Set the card topic using the existing `card.json` tags and choose 1–20 distinct IDs for `game.tags`. The authored order is preserved. This build pins the shared catalog and schemas at the revision in [internal/gamecontract/REVISION](../internal/gamecontract/REVISION). The ID catalog is [internal/game/game-tags.json](../internal/game/game-tags.json).

`game.promoImages` optionally lists one to eight card-relative PNG, JPEG or WebP files, each up to 2 MiB. Push uploads promotion images to your media library for both hosting options.

## Hosting

Use `{"assets":"library"}` in `card.json` to host the game files in your media library. For GitHub hosting, use the repository, ref and pathname of the asset directory.

```json
{"assets":"github","github":{"repo":"owner/repo","ref":"main","root":"assets"}}
```

Push compares the files to the pinned commit before requesting a signed URL for each hosted file. The game launch rule uses the asset manifest marker to receive those URLs. Keep runtime script entry points bundled to avoid relative imports on signed URLs. Pull restores the lock and the available library assets. For GitHub-hosted assets, pull reports the pinned repository, directory and commit you can check out.

## Components

```sh
hearthroom component search --source official
hearthroom component show official/game-core --lang ja --json
hearthroom component add official/game-core --dir my-game
hearthroom component verify my-game
hearthroom component update --dir my-game
```

`official` and `community` resolve through the platform catalog. Other sources use the signed-in account's source list. Join other public GitHub sources by repository or by pasting their source page URL.

```sh
hearthroom component source add github:owner/repo
hearthroom component source ls
hearthroom component source rm github:owner/repo
```

Other sources install from published tags of the form `name@version`. Install checks the selected commit and every packaged file before writing the component lock. An update checks that the current source repository still matches the repository in the lock.

Source authors run `component pack` to refresh file sizes, digests and the source index. It prints the source page link. The source reader supports `README.md` and `README.<language>.md` at the source root and within each component directory. Keep each file within 64 KiB.

Use `component show <id>[@version] --lang <language> --json` to read a component’s title, summary and Markdown instructions. Choose `zh-Hant`, `zh-Hans`, `en`, `ja` or `ko`. Without `--lang`, the site defaults to `zh-Hant`. A missing title or summary translation falls back to English.

For the selected version, the site looks for `README.<language>.md` in the component directory, then `README.md`. The JSON field `readme` contains the Markdown. `readmeLang` identifies the file selected by the site, either a language code or `default` for `README.md`. Both fields are null when no README is available. Older sites may return Markdown without a language code.

To open a pull request, follow the target source's contribution notes and run `component submit --to official` or `component submit --to community`. The command reports the pull request URL and the metadata it regenerated.

## Replay

Run `hearthroom game test my-game --log commands.json --replies tool-calls.json` with Node.js installed. The log can be a command array or an object with a string `seed` and a `commands` array. Each command has a `name`, `args` and optionally `source`. A recorded tool call has `name`, `args` and `valid: true`. The command runs the card's local game definition and returns the final state hash.
