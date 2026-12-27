---
title: Game cards
---

# Game cards

Any card can be submitted as a game, whether its chat page is classic or sandbox, and a reviewer decides whether it is listed on the Games board. A sandbox card can also keep its rules in code: a game core holds the state, every move goes through a command, and a model call can only propose a command, so a turn plays out the same way every time it is replayed. The commands on this page set that up; your own engine works as well.

## Starting a game

```sh
hearthroom game init my-game --engine phaser
```

`game init` creates a new folder with a small playable game. Choose `--engine dom` for a plain web page, `phaser` for 2D, `three` for 3D or `godot` for single-threaded Godot 4 GDScript Web exports. The folder contains:

- `card.json` with the `game` declaration and the asset hosting;
- `rules.json` with the sandbox page mode and a launch rule that loads the game;
- `assets/game/definition.mjs`, the game definition: initial state, commands and their rules;
- `assets/components/`, the game core and engine adapter at pinned versions, recorded in `hearthroom.lock.json`;
- `assets/manifest.json`, the asset list with each file's size and SHA-256;
- `contexts/` with a context and a card tool the game can call a model through;
- `AGENTS.md`, notes for the AI agent working on the card.

Edit the definition, then run `hearthroom media manifest my-game` whenever you add or change a file under `assets/`.

## The game declaration

```json
"game": {
  "engine": "phaser",
  "tags": [19, 21],
  "promoImages": ["promo/1.webp", "promo/2.webp"]
}
```

- `engine` is `dom`, `phaser`, `three`, `godot` or `none`. Players do not see it.
- `tags` are the game's genres, `promoImages` its promo images. Both are described below.

To submit a card you already have, add a `game` declaration to its `card.json` and push; use `"engine": "none"` if it has no engine. A classic card keeps its page mode, and no components, card tools, contexts or card variables are required. For a classic card, `game check` and `card push` check only the declaration, genres and promo images.

## Two kinds of tags

A game card needs both:

- **Topic tags**, in `card.json` `tags`, the same ones every public card uses. At least one has to come from the platform list: run `hearthroom tags --preset --lang <language>` and write the display name.
- **Game genres**, in `game.tags`: 1 to 20 Steam tag IDs, in order of importance. The list is Steam's own tag catalog, with Steam's names in each language; the IDs are the `tagid` values from `https://store.steampowered.com/tagdata/populartags/english`. `game check` rejects an ID that is not in the list.

Players who have played the card can vote on its genres too, so the genres shown on the card page can change over time. Genres marked as adult content are hidden from visitors who have not turned adult content on.

## Components

Components are reusable parts: the 5 stable core components (`game-core`, `engine-phaser`, `engine-three`, `engine-godot`, `multi-context-table`) live in `official/*`, while all other functional components (UI kits, input, AI helpers, templates, FX — plus faster-moving core versions on the same SemVer line) live in `community/*`. See [Component sources](/guides/sources/).

```sh
hearthroom component search --source official
hearthroom component search --source community
hearthroom component add official/engine-three --dir my-game
hearthroom component add community/virtual-input --dir my-game
hearthroom component ls my-game
hearthroom component lock my-game
```

`component add <id>[@version]` downloads the component at a pinned commit, checks every file against its SHA-256, copies it into `assets/components/`, caches its verified manifest under `.hearthroom/component-manifests/`, records it in `hearthroom.lock.json` and refreshes `assets/manifest.json` (pass `--no-manifest` to skip). Without a version it takes the newest one that fits the other components. Its dependencies on components in the official or community source are installed with it. `official/<name>` and `community/<name>` are the same component: `official/*` is the stable release and `community/*` the latest one. A card holds one of them, and components that ask for either use the one in the card. If that one is too old, it moves to a version from its own source that fits every component. Add the other one to switch; it replaces the first. If a new version changes the format of players' saves, the command stops, and `--accept-save-format` continues. Once added, the files belong to the card and follow its hosting.

Versions change only when you run `hearthroom component update`, which also refreshes cached manifests and `assets/manifest.json`. `component verify` checks the installed files against the lock without going online, `component remove <id>` takes a component out and updates `assets/manifest.json`, and `component restore` refills missing locked files or cached manifests from their pinned commits (or `--source-dir` offline). Each component has an agent guide, named in its `component.json`, with the details of its interface.

Components are added when the card is built. Their code runs as part of the card's own scripts, and nothing is loaded from a component source while a player plays.

## Asset hosting

`card.json` chooses where the game's files are served from. One card uses one kind of hosting, and switching between them does not change the game code, as long as every address comes from the asset manifest (`game.assets.url(key)` in the game core).

### Media library

```json
"hosting": { "assets": "library" }
```

`card push` uploads `assets/` to your media library and uses its addresses. The files count toward your library storage.

- A file from the library can be imported with `import()`, fetched with `fetch` and used as a WebGL texture. Load images with `crossOrigin = "anonymous"`, or they cannot be used as textures.
- A Web Worker cannot start straight from a library address. Start a worker from a `blob:` URL and load the library file inside it with `importScripts`, `import()` or `fetch`.

### GitHub

```json
"hosting": { "assets": "github", "github": { "repo": "owner/repo", "ref": "main", "root": "assets" } }
```

The files stay in a public GitHub repository. On `card push` the CLI pins `ref` to a commit, checks that each file in the asset manifest exists there with the same size and SHA-256, and the platform signs each file. Nothing is uploaded, and the platform keeps no copy. Use `game init --hosting github --repo owner/repo` to start this way.

- Files are served from the card's own address under `/gh/`. Images and audio loaded by `<img>`, `<audio>` or the engine's image loader may be sent straight to GitHub where that works for the player's region. Scripts, `fetch` and XHR requests, JSON, WASM, styles and fonts are always fetched through the card's own address.
- Bundle each JavaScript entry into one file. Relative `import` statements, and relative paths inside other files such as an atlas or a stylesheet's `url()`, do not resolve. Load each file by its manifest key instead.
- A `fetch` to `raw.githubusercontent.com` or any other host is blocked by the sandbox. Use the manifest address.
- Public repositories only, Git-tracked files only, up to 100 MiB each. Git LFS, release attachments and private repositories are not supported. The accepted formats are the same as in the media library.
- Anyone can download a public repository. Keep the lorebook, display rules and prompts out of it. GitHub does not allow sexual content and can limit or remove a repository with unusually high traffic; when the repository is gone, so are the game's files.

Promo images are uploaded to your media library with either kind of hosting.

## Promo images

`game.promoImages` lists 1 to 8 images from the card folder, in display order: PNG, JPEG or WebP, up to 2 MiB each, preferably 16:9 with a long side of at least 1280 px. `card push` uploads them to your media library. They go to review with the card and appear on the card page once the game label is confirmed; until then only you see them. The card editor on the website can reorder them but not add or remove them.

Leave `promoImages` out to keep the images already saved. To withdraw a game submission, set `"game": null` and push. When you submit again, leaving `promoImages` out reuses the saved images in the same order, and a new list replaces them.

## Checking and replaying

```sh
hearthroom game check my-game
hearthroom game test my-game --log commands.json --replies tool-calls.json
hearthroom game preview my-game
```

`game check` reports each problem with its file and a code: the game declaration and genres, capabilities the components need, the lock and file hashes, the asset manifest, promo images, hosts the sandbox cannot reach, relative imports under GitHub hosting, a literal value passed to `sdk.save.set` that is over the 64 KiB limit per key, and main-chat card tool steps on a card in world mode (use a context step there). When `.hearthroom/component-manifests/` is missing after cloning a repository, `game check` automatically refills it from the pinned commits in `hearthroom.lock.json` (use `--offline` to disable network calls or `--source-dir` for a local component repository). `card push` itself refuses problems with the declaration, genres, lock, manifest and promo images (pass `--refresh-manifest` to update `assets/manifest.json` before pushing); the rest only `game check` finds, so run it before you push.

`game test` needs Node.js. It replays a command log and recorded model tool calls against the game definition without a browser and prints the final state hash. The same log and replies give the same hash in Node, Phaser and Three.js. The log is a command array, or an object with a string `seed` and a `commands` array; each command has `name`, `args` and optionally `source`. A recorded tool call has `name`, `args` and `valid: true`.

`game preview` renders the full-page game locally with a built-in synthetic SDK (zero credits, offline, mock AI replies), writes phone (`390x844`, touch emulated) and desktop (`1440x900`) screenshots plus `report.json` under `preview/game-shots/`, and exits non-zero if any console, exception or asset-request errors occurred. Pass `--serve` to keep an interactive local URL open, or `--players N` (`2..32`, with optional `--open`) to run the built-in local multiplayer room simulator (cannot be combined with `--check`).

### Find the first changed step

Use `export default` in `assets/game/definition.mjs`. Run the first command before editing the rule and the second after editing it. Use the same synthetic inputs and new file names.

```sh
hearthroom game test my-game --log commands.json --trace before.json
hearthroom game test my-game --log commands.json --trace after.json
hearthroom game compare before.json after.json
```

The trace lists command names, event names and changed paths in step order. To compare amounts too, add `--trace-value /score` to both tests if `score` is always numeric. Only use public names, keys and data. `game compare` reads local files without running the card or calling AI. Add `--json` for an agent.

## Publishing

```sh
hearthroom card push my-game --create
hearthroom card rate my-game
hearthroom card submit my-game
```

A plain push lands on a private trial card you can play right away. `--create` keeps it as your own card, which a submission needs. `--to <roleId>` updates an existing card you own; when updating a public card in place, set a new `media.folder` in `card.json` so uploaded assets do not overwrite files the published version is reading, set `"contexts": []` if you want to clear old contexts, and supply at least one path in `game.promoImages` to replace old promo images. `card submit` sends the last pushed version.

The game label is reviewed alongside the card. The reviewer plays the card and decides whether it is a game. A card whose game label is not confirmed is still reviewed and published under the usual rules, just not listed on the Games board. Each new version is confirmed again; until then, the public version keeps its label.

## Working with an AI agent

The [Hearthroom skills](https://github.com/hearthroom/skills) include a game card skill for agents such as Claude Code and Codex. Give the agent this page, the `AGENTS.md` in the card folder and the agent guide of each component it uses. Every command here accepts `--json`.
