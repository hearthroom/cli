# Game cards with Hearthroom CLI

You can submit a classic or sandbox card as a game. A reviewer decides whether to list it in Games. You can use your own engine or submit without an engine, components, card tools, contexts or variables.

Searching the official and community sources, installing from them and running `game init` need no account. Sign in with `hearthroom auth login` to use other sources.

## Submit an existing card

Add a `game` field to `card.json`. For example, a card without an engine can use this declaration.

```json
{
  "game": {
    "engine": "none",
    "tags": [19]
  }
}
```

Run `hearthroom game check my-game`, then push the changes to a card you own. Once the card meets the usual publication requirements, use `hearthroom card submit my-game` to submit the last pushed version for review. A trial card must first be saved as an owned card with `hearthroom card push --create my-game`.

Classic cards keep their page mode. The CLI checks the declaration, tags and promotion images without checking or publishing a sandbox component lock or asset bundle.

## Start from a sandbox template

To use the counter template, run the following commands.

```sh
hearthroom game init my-game --engine dom
hearthroom game check my-game
hearthroom card push my-game
```

After editing your own files under `assets/`, run `hearthroom media manifest my-game` or pass `--refresh-manifest` to `hearthroom card push`. Adding, updating or removing components refreshes `assets/manifest.json` automatically (pass `--no-manifest` to skip).

The starter includes a local game definition, a launch rule, a context preset and a card tool. The sample plays through local commands. Connecting a model call to the context is an author step.

Set the card topic using the existing `card.json` tags and choose 1–20 distinct IDs for `game.tags`. The authored order is preserved. This build pins the game schemas from `hearthroom/components-community` at the revision in [internal/gamecontract/REVISION](../internal/gamecontract/REVISION). The ID catalog is [internal/game/game-tags.json](../internal/game/game-tags.json).

`game.promoImages` optionally lists one to eight card-relative PNG, JPEG or WebP files, each up to 2 MiB. Push uploads promotion images to your media library for both hosting options. Omit `promoImages` to keep the current images. To withdraw the game declaration, set `"game": null` and push. When you submit again, omit `promoImages` to reuse the saved images in order, or supply a new list to replace them.

## Hosting

For a sandbox game, put the runtime files under `assets/`. The CLI recognizes self-contained GLB models, VRM avatars, KTX2 textures, Radiance RGBE HDR environments and uncompressed Unity Web `.data` archives as data. For Unity Web, set **Compression Format** to **Disabled** in Publishing Settings and export again. Renaming a compressed archive will not convert it. Use a regular image for portraits, backgrounds, share images and game promotion. For each format, the provider controls both new uploads and new GitHub signatures with one setting. You can still check the files offline and preview them locally.

### Media library

Keep `"hosting": {"assets": "library"}` in `card.json`. For a single reusable library file, run `hearthroom media upload my-game/assets/sky.hdr`. To check and push the whole game, run these commands from the parent directory.

```sh
hearthroom media manifest my-game
hearthroom game check my-game
hearthroom card push my-game --dry-run
hearthroom card push my-game
```

Check the list of relative paths, groups and byte sizes. Restore missing files and re-export invalid files. If you deliberately removed a dependency, remove its references and obsolete manifest entry too. A signed-in check reads the library quota. Available space is an estimate because pending uploads can reserve space. A push checks the provider again. Use `--skip-media` only when the required library files can be verified at their saved URLs. It still checks your local files.

Confirm you have permission to redistribute the original files. For VRM metadata in either a GLB or a VRM, check the author, license and usage conditions shown locally. The CLI does not fetch license links or infer commercial use from card visibility. An explicit ban on redistribution blocks delivery. An omitted VRM 1.0 redistribution field defaults to false in the specification. Confirm your rights before sharing, including when terms are custom or missing.

Keep each file at or below **100 MiB (104,857,600 bytes)** on either host. A file even one byte over needs a smaller export. Reduce texture dimensions or mesh detail when the estimated expansion exceeds 16,384 pixels per side, 512 MiB of textures or 256 MiB of geometry per file. Embed dependencies and remove unsupported extensions when exporting. Draco mesh compression (`KHR_draco_mesh_compression`) is not supported yet; turn off Draco when exporting, or switch to `EXT_meshopt_compression` (for example: `npx @gltf-transform/cli meshopt input.glb output.glb`). Renaming the file will not convert it.

### Public GitHub repository

For large files or a bundle that exceeds the remaining library space, you can host the game assets in a public repository. **Anyone can download them.** Publish only files you can share, keeping the same relative paths under `assets/`. Keep private card files and credentials out of the repository. The CLI does not create a repository, publish files or switch hosts for you. Game files served from GitHub use no library space. Promotion images still use the library.

For a **new game**, replace `example/my-game` with your repository and run the following command.

```sh
hearthroom game init my-game --engine godot --hosting github --repo example/my-game --ref main --root assets
```

For an **existing sandbox game**, keep all other fields in `card.json` and add or update only the top-level `hosting` field. Replace the example repository with yours.

```json
{
  "hosting": {
    "assets": "github",
    "github": { "repo": "example/my-game", "ref": "main", "root": "assets" }
  }
}
```

After publishing the assets yourself, run `hearthroom media manifest my-game` and `hearthroom game check my-game`, then try the dry run above. The CLI checks file sizes and SHA-256 digests against a fixed commit. If the saved commit no longer matches the export, the CLI resolves the configured ref again and checks every file before requesting signatures. A successful push records the commit in the component lock. Keep runtime script entry points bundled to avoid relative imports on signed URLs. Pull restores the lock and available library assets. For GitHub hosting, pull reports the pinned repository, directory and commit you can check out.

## Components

```sh
hearthroom component search --source official
hearthroom component show official/game-core --lang ja --json
hearthroom component add official/game-core --dir my-game
hearthroom component verify my-game
hearthroom component update --dir my-game
hearthroom component restore my-game
```

`component add`, `component update` and `component remove` keep `.hearthroom/component-manifests/` and `assets/manifest.json` in sync automatically. When `.hearthroom/` is absent (for example after cloning a card repository), `hearthroom game check` or `hearthroom component restore` refills the cached component manifests from the commits recorded in `hearthroom.lock.json` (pass `--source-dir <repo>` to restore offline from a local component source checkout).

When pushing an updated version over an existing public card with `hearthroom card push --to <roleId> --validate`, set a new `media.folder` in `card.json` so uploaded files do not overwrite assets the published version reads. Omitting `contexts/` keeps the card's existing contexts (set `"contexts": []` in `card.json` to clear them), and omitting `game.promoImages` keeps existing promo images (provide at least one image path to replace them).

`official` and `community` resolve through the platform catalog. Other sources use the signed-in account's source list. Join other public GitHub sources by repository or by pasting their source page URL.

```sh
hearthroom component source add github:owner/repo
hearthroom component source ls
hearthroom component source rm github:owner/repo
```

`official/<name>` and `community/<name>` are the same component at different stages, and a card holds one of them. A component that asks for either is satisfied by the one in the card. If that one is too old, it moves to a version from its own source that fits every component in the card. When there is none, nothing changes, and the message lists who needs what and, if the other source has a version that fits, the command that switches to it. To switch, add the other one: `hearthroom component add community/game-core` replaces `official/game-core` and keeps the asset keys and the other components.

When a new version stores saves in another format, `component add` and `component update` stop and list it, because players of a published card may lose progress. Read the component's notes on old saves, then add `--accept-save-format` to continue.

Other sources install from published tags of the form `name@version`. Install reads the tag from GitHub, asks the site whether the source or commit is blocked, and checks every packaged file before writing the component lock. An update checks that the current source repository still matches the repository in the lock.

Source authors run `component pack` to refresh file sizes, digests and the source index. It prints the source page link. The source reader supports `README.md` and `README.<language>.md` at the source root and within each component directory. Keep each file within 64 KiB.

Use `component show <id>[@version] --lang <language> --json` to read a component’s title, summary and Markdown instructions. Choose `zh-Hant`, `zh-Hans`, `en`, `ja` or `ko`. Without `--lang`, the site defaults to `zh-Hant`. A missing title or summary translation falls back to English.

For the selected version, the site (or the CLI, for a version of a source you added) looks for `README.<language>.md` in the component directory, then `README.md`. The JSON field `readme` contains the Markdown. `readmeLang` identifies the selected file, either a language code or `default` for `README.md`. Both fields are null when no README is available. Older sites may return Markdown without a language code.

To open a pull request, follow the target source's contribution notes and run `component submit --to official` or `component submit --to community`. The command reports the pull request URL and the metadata it regenerated.

## Replay

Run `hearthroom game test my-game --log commands.json --replies tool-calls.json` with Node.js installed. The log can be a command array or an object with a string `seed` and a `commands` array. Each command has a `name`, `args` and optionally `source`. A recorded tool call has `name`, `args` and `valid: true`. The command runs the card's local game definition and returns the final state hash.

Put the game definition in `assets/game/definition.mjs` and use `export default`.
Test runs your local JavaScript. Use trusted code and synthetic inputs. The runner
dispatches all log commands first, then the recorded tool calls with source
`model`. Put model commands directly in the log with `source: "model"` when
order matters. The preview replies object is a different format.

### Find the first difference

Run the same operations before and after editing a rule. Keep traces outside the
card. Each trace needs a new file name.

```sh
hearthroom game test my-game --log moves.json --trace before.json
# Edit the rule.
hearthroom game test my-game --log moves.json --trace after.json
hearthroom game compare before.json after.json
```

For example, both versions might clear their counters at the end of a round.
The final hashes match, but the report can still show a difference earlier.

```text
Step 4 (applied): the changed paths differ at "/counters/full" and "/counters/partial". State values were not recorded.
```

The default trace records each applied command's position, name, event names
and changed paths. A path can change in both runs by different amounts. To see
that difference, add `--trace-value /counters/full` to **both** tests. Repeat
the flag for more paths. Use a JSON Pointer to a numeric field that exists after
every step. Array indices start at zero. Escape a slash as `~1` and a tilde as
`~0`. An added or removed subtree is reported at its root.

Only use public names and keys. A dynamic object key can reveal a person's
identity even if the value is omitted. Do not use private logs, real player
identifiers, hidden settings or conversation text. The CLI cannot determine
whether a name or number is safe to share.

`game compare` only reads two local files. It never loads a card, runs Node,
calls AI or updates progress. Use `--json` for an agent. Check `status` even on
exit code zero. File and format errors exit nonzero.

- `firstDifference` identifies a one-based step in `received` or `applied`, the
  field, and the two recorded summaries. Check the command at that step in the
  original fixture. Missing reasons stay unknown.
- `equal` covers the recorded fields only. The default trace cannot establish
  arrival order, rejected inputs or equality of unrecorded values.
- `incompatible` reports a different baseline, projection, rules or visibility,
  or insufficient evidence. With game-core the rules label uses the definition
  ID and save version. The starting fingerprint covers the seed and initial state.

### Bring your own summaries

Any engine can export ordered JSON. For example, record receipt and selection
separately when a decision can arrive too late.

```json
{
  "version": 1, "rules": "v1", "start": "fixture7", "scope": "public",
  "profile": "controls.v1", "alignment": "id", "complete": true,
  "received": [{"id":"a","at":[8,1],"source":"driver","kind":"brake"}],
  "applied": [{"id":"a","at":null,"choice":"skip","reason":"expired"}]
}
```

Use the same rules compatibility label, initial fixture (including seed),
visibility scope and field/code dictionary version (`profile`) on both sides.
Reserve `game-core` for CLI traces. Optional `model` and `build` labels report
version differences without blocking a comparison. Mark partial captures
`complete: false`. Never let a recording failure affect a move or a save.

- Choose one or both arrays. Array order is authoritative, even on rewind.
  Each `at` is a unique nonnegative [tick, sequence within tick] pair in that
  phase, or `null` for an explicit rejection. Use a stable local action `id`.
  To represent a repeated action, add a positive `occurrence` (default 1).
  Without stable IDs use `alignment: "position"` and one array without IDs.
- Receipt fields in comparison order are `at`, `source`, `kind`, `input`.
  Applied fields are `at`, `command`, `choice`, `events`, `reason`, `before`,
  `after`, `changes`, `values`. Both can add `branch` and `clocks`.
  The first difference in each phase is kept. Receipt is shown first.
  With IDs, related rows come from the other phase by ID and occurrence.
- Use short public codes (letters, digits, underscore, then also dot, colon
  or dash). Use flat maps of codes, numbers or booleans for `input`, `before`
  and `after`, and nonnegative integers in `clocks`. Use arrays of event codes
  for `events` and changed JSON Pointers for `changes`. For `values`, declare
  a top-level `paths` array and provide exactly those numeric fields.
  Exclude raw arguments, free text and private data.

## Local preview

Run `hearthroom game preview my-game` to render a full-page game card locally with a built-in synthetic SDK (offline, zero credits, no push required), capture phone (`390x844`, mobile touch emulated) and desktop (`1440x900`) screenshots under `preview/game-shots/`, and list console, exception and asset-request errors in `report.json`. Pass `--serve` to keep an interactive local URL open, `--players N` (`2..32`, optionally with `--open`) to run the built-in local multiplayer room simulator across multiple seats (cannot be combined with `--check`), `--theme both` for dark and light shots, or `--replies <file>` to supply custom mock AI replies (otherwise schema-valid mock replies are synthesized from `card.json` `tools`, taking the next option of a list each time a context uses the same tool). The preview keeps the [shared event stream](card-contexts.md#shared-event-stream), so `sdk.context.list` shows what each seat was sent; it lasts for one browser tab, and moving the stream back with the main chat is not simulated.

Mock replies fit the schema, not the rules of the game: a card may still refuse one, such as a vote for a player who is out. Offer a retry that makes a new call, or choose the replies yourself in `preview/game-replies.json` or a `--replies` file:

```json
{
  "seat:vote": [
    { "args": { "target": "seat_2", "reason": "Too quiet." } },
    { "args": { "target": "seat_4", "reason": "Changed the story." } }
  ],
  "speak": { "args": { "line": "I saw nothing." } },
  "narrator": "Night falls."
}
```

A key is `<context>:<tool>`, a tool, a context, or `*` for everything else, looked up in that order. A list is used one reply per call, shared by all instances of the context, and its last reply repeats. `{ "status": "failed" }` is a failed call.

### Trying the author DLC switches

The preview answers `sdk.workshop.dlc.list()` and `set()` with three samples: one off, one on, and one that asks the player to confirm. As on the platform, `set()` needs a player click, and DLC with display content run `beforeReload` first and then reload the page once. Switches last until you close the tab.

- `preview/game-dlc.json` replaces the samples. It is an array of `{workshopId, name, summary, kinds, enabled, needsConfirmation, defaultAttached, residentChars}`; `kinds` holds any of `lore`, `display` and `opening`.
- `?dlc=before-start` shows the state before a chat exists, where `enabled` is `null`.
- `?dlc=off` behaves like a host without this feature, and `?dlcConfirm=deny` like a player who declines the confirmation.

The preview does not load a DLC's own scripts, so check the real content in a trial play.

### Trying saves that carry a version

These are not open on the platform yet, so a card has to work without them. In the preview, `sdk.save.version(key)` and the `ifVersion` option of `save.set()` and `save.remove()` can be tried: a write whose version is no longer the current one is refused with `OUTDATED` and changes nothing. A write without `ifVersion` always goes through, so the next one with it is refused once. `?saveGuard=off` behaves like a host without this feature, where they answer `NOT_SUPPORTED`.

## Godot 4 Web exports

Use `--engine godot` with `official/engine-godot` to host single-threaded Godot 4.3+ GDScript Web exports (`variant/thread_support=false`, Compatibility Renderer). Place the exported `game.js`, `game.wasm`, `game.pck` (and optional `game.audio.worklet.js`) under `assets/godot/` and copy `addons/hearthroom/` from `official/engine-godot` into your Godot project so GDScript can call `Hearthroom.dispatch()`, `Hearthroom.run_turn()`, and `Hearthroom.checkpoint()` over `JavaScriptBridge`. Both `library` and `github` hosting accept `.wasm` and `.pck` up to 100 MiB per file (`github` hosting is recommended for large builds). C# and multi-threaded exports are not supported.
