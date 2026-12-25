# Card folder format (formatVersion 1)

A card is a folder. Long text lives in Markdown files so people and agents can
edit it comfortably; short structured fields live in one JSON manifest. The
CLI syncs the folder to the provider section by section and keeps its sync
state in a hidden directory.

```
my-card/
  card.json          manifest (required)
  definition.md      the private definition of the character (roleDetailDesc)
  welcome.md         the opening message (roleWelcome)
  intro.md           optional card page introduction in Markdown (roleReadme); not sent to the model
  card.css           optional card-wide CSS, applied once below display-rule styles; not sent to the model
  opening.html       optional opening page: HTML shown above the opening message of every new chat; not sent to the model
  openings/          optional alternate openings, one Markdown file each, in file-name order
    alt-01.md
  lorebook.json      optional Lorebook
  rules.json         optional display rules ("author asset")
  variables.json     optional card variables: values the story keeps exact from turn to turn
  variables.md       optional rules for those values, for the model
  panel.hbs          optional panel skin that shows the values in the chat
  assets/            media referenced by relative path
  AGENTS.md          written by init and import for coding agents; never sent to the provider
  README.md          optional notes; never sent to the provider
  rating.json        content-rating answers for review (written by `card rate`); never sent to the provider
  .hearthroom/
    state.json       sync state written by the CLI
```

`--create` defaults to **unlisted**: anyone with the link can play the latest saved content, including changes that have not passed review. Creating a card does not submit it for review or add it to public listings. To change an owned card's visibility, use `hearthroom card visibility set private my-card`, `set unlisted my-card` or `set public my-card`. Later pushes preserve its visibility. Trial cards stay private.

## One source folder, several cards

A folder remembers one default target in `.hearthroom/state.json`. After
`push --create`, `push --to <id>` or pulling an owned card, a plain `push`
updates that owned card. It does not switch back to a trial card. Use
`card status <dir>` to check the current link.

You can use one complete source folder for a private backup and another owned
card. Set `BACKUP_ID` and `FORMAL_ID` to your own card IDs, then push the same
files to each:

```sh
hearthroom card status my-card
hearthroom card push my-card --to "$BACKUP_ID" --force
hearthroom card push my-card --to "$FORMAL_ID" --force
```

Switching from one linked owned card to another requires `--force`; the CLI
sends the folder's current content to the new target. If edit A remains in the
folder when you add edit B, both go to the target, even if that target never
received A before. There is no merge between remote cards. Each push preserves
the target's visibility and does not submit an update for review. Public-card
players still receive the approved copy until an update passes review.

Keep the complete working files in version control. To compare another remote
card, pull it into a new folder, inspect the differences, then apply the wanted
changes to your source. `pull <id> my-card --force` replaces the local source
with that remote copy; pushing it elsewhere can overwrite a newer version.
When optional reads succeed, pull removes obsolete CLI-managed files, including
`lorebook.json`, `rules.json` and extra immediate `openings/*.md` files. It keeps
notes, assets, non-Markdown files and nested directories. Older CLI releases
can leave those optional files behind; a fresh comparison folder avoids mixing
them. Treat pull warnings as an incomplete read and resolve them before pushing.

For trial testing alongside owned cards, keep a separate trial folder with its
own sync state and copy the wanted authoring content into it. There is no
`--trial` switch. Pulling a trial card does not recover its original trial key,
so the next plain push from that pulled folder creates a new trial slot.

## card.json

```json
{
  "formatVersion": 1,
  "name": "Mira",
  "summary": "A lighthouse keeper on a stormy island.",
  "tags": ["drama", "slow-burn"],
  "type": "story",
  "sex": "",
  "playerName": "",
  "nickname": "",
  "language": "en",
  "outputContract": "",
  "customInstructions": "",
  "talkExample": [
    {"roleType": "user", "content": "Is the light on tonight?"},
    {"roleType": "ai", "content": "It always is."}
  ],
  "prologue": ["You arrive at dusk."],
  "cardMeta": {"creator": "…", "characterVersion": "1.0"},
  "responseDefaults": {"perspective": "third_limited", "length": "target", "lengthTarget": "1200"},
  "media": {
    "portrait": "assets/mira.png",
    "background": "",
    "backgroundLandscape": "assets/mira-wide.png"
  }
}
```

| Key | Provider field | Notes |
|---|---|---|
| `name` | `roleName` | required |
| `summary` | `roleDesc` | one-line public summary for board tiles; the longer card page introduction is `intro.md` |
| `tags` | `roleTag` | up to 10 tags; public publication requires at least one platform preset category or play-style display name (`hearthroom tags --preset --lang <language>`, not the URL `key`). Custom tags remain optional; drafts, trial cards, and `unlisted` cards do not require a preset tag |
| `type` | `roleType` | `companion`, `story`, `game`, `generator` |
| `sex` | `roleSex` | stored as-is |
| `playerName` | `userName` | what the card calls the player |
| `nickname` | `nickname` | what `{{char}}` expands to when it differs from `name` |
| `language` | card language | required, one of `zh-Hant`, `zh-Hans`, `en`, `ja`, `ko` (`card push` and `card check` refuse anything else); set when the card is created (a Chinese card can later switch between `zh-Hant` and `zh-Hans`: change it here and push); it picks the leaderboard, the field limits (`en` gets the longer ones) and the Chinese script players convert from |
| `outputContract` | `roleOutputContract` | |
| `customInstructions` | `customInstructions` | |
| `talkExample` | `talkExample` | `roleType` is `user` or `ai` |
| `prologue` | opening prologue options | player-side first lines |
| `cardMeta` | `cardMeta` | Character Card V3 provenance, kept verbatim |
| `model` | `model` | optional `{ "prefer": [...] }` list of 1–5 `modelId` or series (`group`) names from `hearthroom models --author` (never lane codes). Sets the card's default model order before the player picks one; `{}` clears, omission preserves. A model withdrawn later does not block pushing other changes; the push reports it and what new players get instead |
| `responseDefaults` | `responseDefaults` | optional author defaults for the player's response preferences (see [Response defaults](#response-defaults)) |
| `tools` | `tools` | Private terminal output declarations; omission preserves, `[]` clears. See [Terminal tools](https://github.com/hearthroom/cli/blob/main/docs/card-tools.md). |
| `coverSensitive` | site cover flag | Optional boolean for an owned card. `true` marks the cover, `false` clears the author mark, and omission preserves the saved value. |
| `media.portrait` | `roleAvatar` | relative path under `assets/` or an absolute URL |
| `media.background` | `roleBackground` | same; on Arkolink the portrait doubles as the background |
| `media.folder` | — | media-library folder for body/display assets; defaults to the card name on the first push (see [Media folder](#media-folder)) |
| `media.backgroundLandscape` | `roleBackgroundLandscape` | optional landscape (16:9) background; the chat page prefers it on wide screens and falls back to the portrait one. Both are cropped to cover the screen, so keep important elements in the central 75% |
| `media.share` | `roleShareImage` | optional 1.91:1 link-preview image (1200×630) shown when the card's link is shared on Discord, LINE, X and similar. Put the title and main subject in the centre and keep the sides to background only, since some platforms crop to 2:1 or show a square thumbnail. Without it, previews use `media.backgroundLandscape`, then the portrait |

Unknown keys are preserved on load and save and never sent to the provider.

### Clearing opening content

Opening fields are independent on push:

| Local source | Explicitly clear | Leave the remote field alone |
|---|---|---|
| `welcome.md` | Keep the file empty (or only its placeholder comment) | Omit the file |
| `openings/*.md` | Keep an empty `openings/` directory | Omit the directory |
| `card.json.prologue` | Set `"prologue": []` | Omit the key |

For a page opening, set `"openingMode": "page"` in `rules.json`, empty
`welcome.md`, remove the alternate Markdown files while keeping `openings/`,
and set `"prologue": []` to clear all three. Only clear the opening choices if
you also intend to remove them. `welcome` in `card.json` is not the opening
message; the message lives in `welcome.md`.

Owned cards still skip an empty opening message unless the card uses the page
presentation, has an opening page, or supplies opening choices. The author
asset is saved before the opening message. Trial updates read the existing
opening fields and carry forward those absent locally, because their API
replaces the whole opening section.

### Response defaults

Players can tune each conversation under **Response preferences**: who may
write the player character's part, prose style, narrative perspective, reply
length and pacing, each with an optional one-line note. The platform picks a
default for each. `responseDefaults` replaces those defaults for this card,
for example a card that is meant to be read in third person, or one whose
status blocks need long replies:

- A player who has not changed an axis gets your value, and the preferences
  panel shows it selected. "Reset" returns to your value.
- An axis where the player picks a different option uses the player's
  choice, and your note, custom style or length target for that axis stops
  applying with it. Picking your own option again changes nothing: it is
  still your default, with your note and text.
- Changing `responseDefaults` and pushing reaches existing conversations from
  their next reply, except on axes the player has changed.

| Key | Values |
|---|---|
| `agency` | `protect` (never writes the player's part, the platform default), `coauthor` (may write the player character's words, actions and decisions). Older folders may still carry `assist` or `lines`; the server reads them as `protect` and `coauthor`, but a push now asks you to update the value |
| `style` | `default` (the platform writing guide: dialogue carries the scene, narration only does its own job; the platform default), `guided` (lighter guide that defers to your material), `card` (no platform guide; your definition and examples set the voice), `custom` (needs `customStyle`) |
| `customStyle` | style description, at most 1000 characters; only with `style: custom` |
| `perspective` | `card` (follow the material, the platform default), `first_user` (the player character is “I”), `second_user`, `third_limited`, `third_omniscient`. The server reads and stores legacy `first_character` as `card`. |
| `length` | `auto` (the platform default), `recommended` (2 to 5 paragraphs, about 2500 characters), `target` (needs `lengthTarget`) |
| `lengthTarget` | one of 200, 300, 400, 500, 600, 800, 1000, 1200, 1500, 2000, 2500, 3000, 4000, 5000, 7000, 10000 (characters; words for English); only with `length: target`. A string or a number |
| `pace` | `natural` (the platform default), `linger`, `advance` |
| `agencyNote`, `styleNote`, `perspectiveNote`, `lengthNote`, `paceNote` | a one-line refinement of that axis, at most 200 characters; where it differs from the option, the note wins |

Older folders can contain `vivid`. It uses `default` during play.

Leave out any key to keep the platform default for it. To remove every
default from the server, set `"responseDefaults": {}` and push; deleting the
key from card.json leaves the server's copy untouched. `hearthroom validate`
checks the values before a push.

## Markdown files

- `definition.md` → `roleDetailDesc`. `welcome.md` → `roleWelcome`.
- `intro.md` → `roleReadme`: the introduction shown on the public card page,
  like a repository README. It is never sent to the model during chat. The
  file is optional: without it the card page keeps whatever introduction it
  has; an empty file (or one holding only a comment) clears it. `card pull`
  writes it only when the card has an introduction. It is not called
  `readme.md` because on macOS and Windows that is the same file as
  `README.md`, the private notes.
- `openings/*.md` → alternate openings, sorted by file name.
- `opening.html` → the author asset's `openingPage`: an HTML page (styles,
  scripts and handlers allowed) shown at the top of every new chat, above the
  opening message, in its own sandboxed frame on a light background. Players
  see it; the model never does. Buttons in it can call `hearthroom.fill(text)`
  to put a line in the player's input or `hearthroom.send(text)` to send it as
  the player's first message (sent only right after the player clicks; otherwise
  filled), and text the page copies to the clipboard is filled too. It is
  pushed on its own when the folder has no `rules.json` or `card.css`. An empty file
  clears the stored page, and so does removing a page this folder pushed or
  pulled (on a provider that supports clearing; an older one leaves the page).
  See [Missing files](#missing-files). `card pull` writes it when the card has one. When the size limit
  allows pages above 512 KiB, such a page is sent on its own after the display
  rules and read back separately by `card pull`; if the provider can no longer
  supply it, pull keeps the local `opening.html` and says so. A card with opening choices or an opening
  page may leave `welcome.md` empty: the player speaks first. `card import`
  writes it from an AI Fengyue card's detailed introduction or a RiliAI card's
  `introPage`. The page has its own size limit, separate from `card.css`'s:
  the limit stated by the platform contract (`openingPageMaxBytes`, 100 MB
  or 100,000,000 bytes), counted in UTF-8 bytes after `assets/…` references are rewritten
  to their URLs. Images embedded as `data:` URLs and long inline scripts
  are what usually push a page over it: upload them with
  `hearthroom media upload`, or put them under `assets/` (push uploads them
  and rewrites the references), and reference them by URL so `opening.html`
  keeps only the layout. `card check` reports the size, and `card push` stops
  before writing card content.
- A file whose only content is an HTML comment (`<!-- … -->`) counts as empty.
- Text is trimmed. Line endings are normalised to `\n`.
- Any `assets/…` reference inside these files, Lorebook entries or rule
  replacements is uploaded on push and rewritten to its served URL in the
  payload. The local files keep the relative path.

## Media folder

Card image fields use separate card-bound storage. `card push` obtains the
private owned/trial card identity before uploading local card images. Equal
filenames never overwrite another card's image. New card images are absent
from the personal library, cannot be deleted there, and do not consume its
quota. Picking an owned image URL creates an independent card copy; arbitrary
new external URLs require downloading the image into `assets/` first. The
avatar aliases the background slot; an explicit background takes precedence.

Body/display assets are uploaded into one folder of your media library,
and the served URL mirrors the path: `assets/art/expr/happy.webp` becomes
`<libraryPrefix>/<folder>/art/expr/happy.webp`. Paths are case-sensitive;
non-ASCII folder names are percent-escaped in the URL.

The library accepts images (PNG, JPEG, GIF, WebP, SVG), video (MP4, WebM),
audio (MP3, WAV, Ogg), fonts (WOFF, WOFF2), code (`.js`, `.mjs`, `.wasm`) and
data (`.json`). The type is declared from the file extension and the provider
checks the bytes, so keep the extension true to the content. QuickTime `.mov`
is refused; export the video as MP4 (H.264) first.

- The folder is `media.folder` when set, otherwise the card name. The first
  push records it in `.hearthroom/state.json`, so renaming the card later does
  not move its files. A folder that already held uploads before this field
  existed keeps its old name until `media.folder` is set.
- To rename the card's folder, run `media mv <old> <new>`: it shows which of
  your cards still use the old URLs, and `--yes` confirms the move. Legacy
  card-image references block a move even with confirmation. A file's
  URL is its path, so the old URLs stop working. Then set `media.folder` to the
  new name. A push also follows files that were renamed or moved on the
  website, and uploads again any that were deleted there.
- Setting `media.folder` to a new name without moving uploads the files again
  under it. The old copies stay in the library; `media ls --q <old>/` and
  `media rm` remove them. `media rm` keeps files a public card or a card in
  review still uses, and asks for `--yes` where only drafts, older versions or
  already played cards use them.
- On the first push into a folder this card has not uploaded to, the CLI stops
  if the folder already holds other files, because an upload with the same
  path updates body/display references. Legacy card-image references block
  replacement. Set `media.folder` to a
  new name, or to that name to share the folder on purpose (one series, one
  folder).
- A directory reference is uploaded whole: `"assets/art/expr/"`, or a path
  with a placeholder such as `assets/art/expr/$1.webp` in a rule replacement or
  `` `assets/art/expr/${mood}.webp` `` in a script. Every file under that
  directory is uploaded and the directory part is rewritten to its served URL,
  so file names can be chosen at runtime. Name such files after the values the
  card produces (`happy.webp` for `<face>happy</face>`).
- Generated images: `media generate --out assets/portrait.png` downloads the
  result into the folder, so the card references it like any other asset;
  `media generate --dir <folder>` saves it in the library instead and prints
  its URL. A card image field adopts it as an independent copy; Markdown
  continues to use the library URL. `--dir` is optional and consumes quota.
  Later images of the same character take the portrait as a reference:
  `--image <library path or owned image URL>` keeps the face, hair and outfit.

Existing library-backed card images remain library items and count toward
quota pending a separately authorized migration. An unchanged `card pull
--download` followed by push retains its previous image URLs; changing a
local card image uploads a new card-bound copy. A file used both in a card
image field and in Markdown has separate destinations and sync records.
Unattached completed uploads can be cleaned up after 24 hours; images used by
retained card versions remain available. The CLI persists creation identity
and completed image URLs so a retry can resume the same card.

## lorebook.json

Lorebook keywords and secondary keywords need `/pattern/flags` syntax for regular expressions (for example, `/chapter[4-6]/`, with flags optional); without the `/…/` delimiters, they are matched as plain text.

```json
{
  "name": "Island",
  "entries": [
    {
      "name": "The lamp",
      "content": "The lamp burns whale oil and must be trimmed at dusk.",
      "keywords": ["lamp", "light"],
      "secondaryKeywords": [],
      "semanticRecall": false,
      "constant": false,
      "disabled": false,
      "triggerRegion": "both",
      "matchOptions": null
    }
  ]
}
```

`id` fields appear after `pull` or a push to an owned card; they hold the
provider's ids and let later pushes update instead of duplicate. Only entries whose local content or options changed since the last sync are sent as updates, and book-level `metadata` is sent only when `name` in `lorebook.json` actually changed (preserving any online Lorebook description or tags). `disabled: true` keeps an entry in the uploaded Lorebook with its enabled state turned off. To delete a CLI-managed entry from an owned card, remove it locally and push with `--prune`. Without that flag, push lists the entries it would delete and stops before writing the Lorebook. Entries created by other tools are kept. Empty entry content is rejected rather than silently omitted.

### Resolving Lorebook push conflicts

`card pull` and `card push` record the remote Lorebook's `version` and bound `lorebookId` in `.hearthroom/state.json` (selecting the card's latest bound Lorebook, matching the web editor). If the Lorebook was edited on the web since the last sync—or if the card's bound Lorebook was switched or unbound on the server—`hearthroom card push` stops before overwriting online edits (`409 version_conflict` or bound-book mismatch):

1. Run `hearthroom card pull <roleId> <dir> --force` to fetch the latest online `lorebook.json` and merge your local edits. If the folder keeps `worldbook/*.md` entry sources, `pull` warns that only `lorebook.json` was updated—sync `worldbook/*.md` before running `hearthroom lorebook build` so local builds do not overwrite pulled changes.
2. Only pass `hearthroom card push <dir> --force` when you intentionally want local files to overwrite online Lorebook changes (push prints an explicit overwrite warning and never re-binds a previously unbound Lorebook ID).

### Per-entry Lorebook editing (concurrent workflows)

When an author edits a Lorebook in the web editor while an AI agent or collaborator edits the same Lorebook from the CLI, use `hearthroom lorebook entry` on the linked owned card folder instead of pushing the whole `lorebook.json`:

- `hearthroom lorebook entry list [dir]` — list remote entries, their `id`, category, status, keywords, and the current Lorebook `version`.
- `hearthroom lorebook entry get [dir] <entry>` — read one remote entry by `id` or unique `name`.
- `hearthroom lorebook entry add [dir] (--file <md-or-json> | --name ... --content ...)` — append one entry (creating and binding a Lorebook if the owned card does not have one yet).
- `hearthroom lorebook entry update [dir] <entry> (--file <md-or-json> | --content ... --keywords ...)` — patch only the specified entry, leaving all other entries and book-level metadata (`name`, `description`, `tags`) untouched.
- `hearthroom lorebook entry delete [dir] <entry>` — delete one remote entry.

Each write sends `expectedVersion` from `.hearthroom/state.json` (or `--expected-version <n>` after inspecting live entries on a `409` conflict) and updates that entry's content, hash, and version in local `lorebook.json` and `.hearthroom/state.json`, so a subsequent `hearthroom card push` treats the entry as already synced. Markdown source files under `worldbook/*.md` are not rewritten automatically.

`semanticRecall` defaults to on for new entries. Set it to `false` to allow only keyword or regular-expression activation; constant entries and content already retained in a conversation stay available. Set it to `true` to enable semantic recall again. An omitted field in a patch preserves the saved setting. Markdown entry sources accept `semanticRecall: false` or `semanticRecall: true` in their frontmatter.

Turn off semantic recall on an entry when it must only appear once its keywords match, for example to keep a story reveal in order. Agent semantic lookup also excludes it; explicit list, read and text search remain available. Split pieces of one logical entry stay together: if any piece has semantic recall off, the group is keyword-only.

### Lorebook recall allowance

Each turn, newly triggered entries can take up to about one-eighth of the model's context; entries matching the current message come first, and an entry too long to fit is skipped for the next one.

The allowance follows the selected context tier, measured in tokens, and includes the entry's formatting. Always-on entries and entries retained from earlier turns do not use this new-entry allowance. Among new entries, current-message keyword matches come before matches from recent messages, followed by semantic candidates; competing entries are ordered by reranker score when available. Selected entries are sent in author order. Keep each entry to roughly 500 characters where possible, and keep always-on entries concise; this is writing advice, not an upload limit.

## contexts/ and named Lorebooks

Contexts let one configuration keep separate model histories, presets and Lorebooks.
This format requires a provider that has enabled contexts. Push runs an author-only
preflight before uploading assets or writing configuration content; a disabled or
unsupported provider stops the push. The same format works for owned and trial cards.

```
my-card/
  contexts/
    settle.json
    settle.preset.json
  lorebooks/
    rules.json
    faction.json
```

The filename is the stable source ID, using 1–64 ASCII letters, digits, `_` or `-`.
The `id` inside the file must match it. A context cannot use the reserved ID `main`.
These IDs survive publishing and restoring versions, even when the provider creates
new internal copies of the books. They are not remote UUIDs.

`card pull --force` rewrites `contexts/` from the provider: it keeps only
`<id>.json` and `<id>.preset.json` for each declared context and removes other
JSON files in that folder. Keep notes or shared preset drafts elsewhere.

This example was written for this guide. `contexts/settle.json`:

```json
{
  "id": "settle",
  "name": "Turn settlement",
  "preset": "contexts/settle.preset.json",
  "worldbooks": ["rules"],
  "history": "none",
  "assembly": "platform",
  "playerLore": "deny",
  "stream": false,
  "visible": true,
  "input": {
    "schema": {
      "type": "object",
      "properties": {"turn": {"type": "integer"}},
      "required": ["turn"],
      "additionalProperties": false
    },
    "maxBytes": 16384
  },
  "contextBudget": 64000,
  "maxOutputTokens": 2048
}
```

`name` is required and limited to 100 characters on one line; keep it within
16 characters when possible so it fits a player tab. `visible: false` hides the
tab contents, while call counts and charged credits remain visible to the player.
A context may reference only this configuration's declared tools and its author's
bound Lorebooks; a DLC uses its own tools and Lorebook sources.

The preset file contains the same preset document format as a custom preset:

```json
{
  "schemaVersion": "hearthroom.st-preset.v1",
  "st": {
    "prompts": [
      {"identifier": "main", "role": "system", "content": "Resolve the supplied turn using the configuration's rules."},
      {"identifier": "chatHistory", "marker": true},
      {"identifier": "input", "role": "user", "content": "{{lastUserMessage}}"}
    ],
    "prompt_order": [{"character_id": 0, "order": [
      {"identifier": "main", "enabled": true},
      {"identifier": "chatHistory", "enabled": true},
      {"identifier": "input", "enabled": true}
    ]}]
  },
  "selection": {"profileId": 0, "excludedEntryIds": [], "acceptedAdaptationIds": [], "excludedFields": []}
}
```

The CLI sends the document, never the local path. Preset paths must stay inside
the configuration folder; absolute paths and symlinks that escape it are refused.
The provider freezes the compiler version and compiled plan with the configuration
version. Preset documents and declarations are readable only by their author;
player SDK operations cannot list or download them.

`lorebooks/rules.json` keeps a separate source identity and sync state:

```json
{
  "id": "rules",
  "name": "Settlement rules",
  "mainRecall": false,
  "entries": [{"name": "Turn order", "content": "Resolve travel before encounters.", "keywords": []}]
}
```

The existing `lorebook.json` remains supported independently. `mainRecall: false`
keeps a named book out of the main conversation's recall pool; its declared contexts
can still use it. Each named book preserves its own remote ID, version, entry mapping
and interrupted-batch progress in `.hearthroom/state.json`. The CLI never substitutes
the most recently bound book for a missing named source.

| Context field | Values and default |
| --- | --- |
| `history` | `append` (default), `none`, or `window` |
| `assembly` | `platform` (default) or `client` |
| `playerLore` | `deny` (default) or `allow` for player-added Lorebook candidates |
| `tools` | IDs of tools declared by the same source; omitted means none |
| `include` | `{"from":"main","turns":4}` or `{"from":"another_id","instance":"npc_1","entries":4}`; only visible conversation text is included |
| `model.family` | An existing public catalog family; omitted uses the player's current model |
| `input` | A bounded object JSON Schema; default maximum 16 KiB, configurable up to 64 KiB |
| `contextBudget` | Input/output context budget in tokens; default 64000 |
| `maxOutputTokens` | Output allowance; default 2048, within the context budget |
| `thinking` | `default` (omitted) keeps the model's own setting; `off` runs without thinking on models that can turn it off, and models that decide for themselves keep theirs |
| `voice` | `dialogue` (default when omitted) injects the platform spoken-line guide (table talk, quips, NPC replies, judge verdicts; applies only to spoken fields and leaves JSON/tool arguments intact); `narrative` uses `main`'s default prose writing guide; `none` injects no platform voice guide (pure compute/JSON). Optional `{{voiceSlot}}` in the preset controls placement (empty when `none`); skipped when the preset includes `{{writingStyleSlot}}` |
| `maxChargePerCall` | Optional admission-estimate ceiling in credits; not a guarantee of the final usage charge |

A configuration can declare up to 32 contexts and bind up to 64 named Lorebooks.
Preflight reports each context's compiled fixed-prefix size, included materials and
provider-estimated credits. It rejects fixed material that does not fit the budget.
The estimate includes possible compaction; the final charge follows actual usage.
The CLI does not calculate model prices. Enabling `playerLore: "allow"` also prints
an author warning to keep high-value private material out of that context.

For advanced main-history composition, add `"main": {"assembly": "client"}` to
`card.json`. The script must register its main compose handler and provide the round's
messages; static preflight cannot prove that handler runs. Try the card before sharing
it. Platform assembly preserves the platform's prefix behavior; with client assembly,
prefix stability depends on how the script maintains its messages.

To remove all context declarations, remove their declaration files and add
`"contexts": []` to `card.json`. To remove all tracked named sources, remove their
files, add `"lorebooks": []`, and push with `--prune`. An empty directory by itself
does not clear a remote section. On an owned card, `--prune` unbinds only named sources
tracked by this folder; it keeps untracked books and their content. An explicit trial
`worldbooks` section replaces its named sources; omitting it preserves them. Removing
a source still referenced by a context is rejected before the trial is changed.

A successful pull writes every named book and private preset separately. It removes
obsolete managed JSON files after successful reads; a failed optional read keeps that
source file and reports a warning. Resolve pull warnings before pushing again.

## card.css

`card.css` contains plain CSS for the whole card, without `<style>` tags or a
find pattern. It applies once per play page, below styles in display rules, and
never enters the model prompt. Only this stylesheet automatically maps known
AI Fengyue chat-element selectors; other selectors apply as written, and
authors do not choose a style source. Put new Fengyue CSS here rather than in
display rules.

The file is optional. A folder that never had it leaves the stored CSS alone; an
empty file clears it, and so does removing one this folder pushed or pulled (see
[Missing files](#missing-files)). Its limit is 524288 UTF-8 bytes (512 KB) after relative asset
URLs are rewritten, counted separately from the opening page's own limit
(`opening.html`). `assets/...` URLs use the same upload and rewrite path as rules.
`card import` writes AI Fengyue's built-in CSS and RiliAI's `injectStyles` here.
Reimport an older Fengyue card to use the latest Fengyue compatibility.

Imports and older folders may carry `cardCssDialect` in `rules.json`
(`rili`, `fengyue-v2`, `fengyue`, `tavern`, `mmd`, or an explicit empty string). New
Fengyue imports use `fengyue-v2` for source-platform base styles; RiliAI imports
use `rili`; older hints keep their original rendering. This is a compatibility
hint: retain it on round-trip, omit it for new handwritten CSS, and use an empty
string to clear a stored hint. Omitting the key preserves the stored hint.

## rules.json

```json
{
  "rules": [
    {"id": "bold", "name": "bold", "find": "\\*\\*(.+?)\\*\\*", "replace": "<b>$1</b>", "enabled": true}
  ],
  "mountTrigger": "",
  "mountLayer": "under",
  "pageMode": "classic"
}
```

`mountLayer` is `under`, `over` or `cover`; `pageMode` is `classic`,
`immersive` or `sandbox`. `id` defaults to `rule-NN`.

`cardFormat` is empty (MMD-style), `tavern` (styles scoped to messages) or
`fengyue` (imported from AI Fengyue: page-wide styles that follow the light or
dark theme).

Display-rule styles keep their original policy: existing `cssDialect` values
(`fengyue`, `tavern`, or `mmd`) and compiled style markers remain in effect;
otherwise styles follow `cardFormat`. The CLI preserves saved hints on
round-trip. Display rules do not gain automatic Fengyue selector mapping.
AI Fengyue imports put
page-wide styles in `card.css`, rather than adding a rule that matches the last
character of each message. Ordinary display rules still require a non-blank
`find`; use `card.css` for styles that do not replace message text.

When styles meet, platform defaults and the site's theme come first, then
`card.css`, then enabled display-rule styles. Existing Fengyue hints retain their
compatibility behavior, including dark-mode selectors and mapped chat elements.

`openingMode` is how a new chat opens: `greeting` (the opening message in
`welcome.md` starts it; tapping an opening choice fills the player's input) or
`page` (the player starts from `opening.html` and the opening choices; tapping a
choice sends it as the player's first message, and `welcome.md` may be empty).
Without the key the site keeps the card's current choice; a new card opens with
`page` when `cardFormat` is `fengyue` and with `greeting` otherwise. `card import`
writes `page` for AI Fengyue and RiliAI cards, and `card pull` writes the key only
when it differs from that default.

`sharedState` declares the polls and counters players can write on this card:

```json
"sharedState": {
  "polls": { "p1-4": { "options": ["a", "b", "c"], "share": true } },
  "counters": { "boss": { "goal": 100000, "maxStep": 50, "perMember": 500, "period": "week" } }
}
```

Keys and option IDs are 1–64 letters, digits, `.`, `_` or `-`, starting with a letter or digit. At most 16 polls and 16 counters; a poll has 2–12 unique options, and `share: true` also allows it on share links. A counter needs `maxStep` (1–1000 per write) and `perMember` (each player's cap per period); `goal` is optional and `period` is `none`, `day` or `week` (UTC+8). `card check` reports a bad declaration. Pushing a file without `sharedState` leaves the server's declaration alone; write `"sharedState": {}` to clear it. Public cards carry it through review with the rest of the card.

### Sharing images and text

Card scripts can offer image and text sharing from a player’s button click. In HTTPS card frames, the host delegates `web-share` and `clipboard-write`: `navigator.share` can receive a prepared image `File` plus text; `navigator.clipboard.write` with `ClipboardItem` can write a PNG, and `navigator.clipboard.writeText` can write a caption. These are browser APIs, not new `sdk` methods or HTTP endpoints.

Prepare the file before the click, then call the action directly in the click handler to retain user activation. Check `navigator.share`, `navigator.canShare({ files: [file] })`, `navigator.clipboard.write` and `ClipboardItem` before offering the corresponding action. Browser, operating system, permissions and receiving app determine support; image and text may not both survive sharing. Catch rejection and cancellation; offer image download and selectable caption text when unavailable or denied, and do not automatically reopen a cancelled share sheet. The host does not delegate `clipboard-read`. Opaque-origin local previews can still reject these APIs; verify the real cross-origin card on the target device.

### Share links that carry a context

Card scripts can create a share link that carries a context code: a friend who opens it gets the same code back, so the card can show “your friend picked this, your turn”. `sdk.share.link(code)` (classic cards: `window.stage.share.link`) returns this card's share link synchronously: the card page `/cards/<number>` with the signed-in player's referral code, plus `?share=<code>` when a code is given. Build the link before the click and pass it to `navigator.share` inside the click handler.

On the friend's side, `sdk.share.context` holds the code; it is `null` when there is none or while the player views a past conversation. A code is 1–64 ASCII letters, digits, `.`, `_` or `-`, starting with a letter or digit; otherwise sandbox cards throw `SHARE_CONTEXT_INVALID` and classic cards get `null`. The platform only delivers the code: it never reaches the model and carries no player data, and anyone can type one, so accept only codes your card defines. Whether the friend already has a save is the card's call (for example `sdk.archive.list()`; a guest has none).

`sdk.share.audience` says who can open the link: `author` (a private card, a new friend cannot), `link` or `public`. With the platform switch off, `sdk.share.enabled` is false, `context` is `null` and `link()` returns the plain card link. `sdk.share.qr(text)` returns `{ size, path }` (an SVG path on a `size` × `size` grid) for your share image. `share:change` fires when the referral code arrives late. Test a context on the draft with `?mode=source&share=<code>`; `card preview` has no share link (`HOST_DENIED`).

### Polls, counters and share responses

The polls and counters declared in `sharedState` are shared by everyone who plays the card. `sdk.shared` (classic cards: `window.stage.shared`) reads and writes them:

- `read(keys)` takes one key or up to 16 and returns `{ [key]: { kind: 'poll', counts, total, mine? } | { kind: 'counter', total, mine?, goal?, reachedAt?, previous? } }`. Undeclared keys are left out. `mine` is the player's own vote or contribution and is missing for guests; `previous` is the previous period's total.
- `vote(key, option)` returns `{ mine }`. Each player can vote or change their vote at most 10 times a day per poll, the first vote included; voting for the same option again does not count.
- `add(key, delta)` adds a whole number from 1 to the counter's `maxStep` and returns `{ total, mine, reachedAt }`. Past `perMember`, only the remainder is added; once nothing more fits it answers `LIMIT_REACHED`.
- `leaderboard(key, { limit })` returns `{ items: [{ rank, name, value }], mine? }`: this period's top contributors (10 by default, at most 50) under their public nickname. Test accounts are never listed. A counter's `total`, `mine` and leaderboard all start again each period.

Anyone can read; writing needs a signed-in player who has played this card (opening a conversation is enough). Nothing is pushed to the card: read again on your own schedule, at most once every 10 seconds. You can try all of this on any card you author, including a new private card and a trial card from `card push`: your numbers are kept apart from the players'.

Share responses build on share links. `sdk.share.tallyLink(code, pollKey)` creates a link with a platform token (`?share=~XXXXXXXX`) for a poll declared with `share: true`. It is asynchronous, so create it before the click; the same code and poll give back the same link, a player can make 20 a day, and a link works for 90 days. A friend who opens it reads the code as `sdk.share.context` and the question as `sdk.share.poll` (`{ key, options }`, otherwise `null`), and answers with `sdk.share.respond(option)`. These answers are kept per link, apart from the poll's own votes. The sharer reads `sdk.share.results()`, a list of `{ context, pollKey, total, counts, updatedAt }` for the links they made: `total` is live, while `counts` appears once 3 friends have answered and updates once a day. The card never learns who shared or who answered. A card may unlock its own content from these numbers; they never grant platform credits.

Both page modes use the same uppercase error codes: `SHARED_DISABLED` (the platform or the author paused it), `NOT_DECLARED`, `OPTION_INVALID`, `NOT_ELIGIBLE` (not played yet, or answering your own link), `UNAUTHORIZED` (signed out), `RATE_LIMITED` (wait and retry), `LIMIT_REACHED` (`err.data.reason` is `goal` or `limit`) and `HOST_DENIED` (an older player page; while viewing a past conversation or a review playtest, only reads work; `tallyLink` on a card that was never submitted or given a visibility, such as a trial card, because nobody else can open it). Author playtests (`?mode=source`) and test accounts write to their own numbers, kept apart from the players'; `hearthroom card state` shows, pauses and resets them.

### Missing files

`rules.json`, `card.css` and `opening.html` are saved together, and any one of
them is enough. All three follow the same rule, on owned and trial cards:

| In the folder | What `card push` does |
|---|---|
| The file was never there | Keeps what the site has |
| The file was removed after this folder pushed or pulled it | Clears it on the site |
| The file is empty (or `{"rules": []}` in `rules.json`) | Clears it on the site |

The push says what it kept and what it cleared, and `card push --dry-run` lists
what would be cleared; restore the file to keep it. `card check` does not read the
site, so it lists only files this folder pushed or pulled before.
Keeping or clearing `rules.json` covers the page settings in it too:
`mountTrigger`, `mountLayer`, `pageMode` and `cardFormat`. To clear only the
rules, keep the file and the settings you need, such as
`{"rules": [], "pageMode": "sandbox"}`; the push then says it cleared the display
rules.

When a push clears the opening page or `rules.json` and the card, set to open on
its page, has neither a page nor opening choices left, new chats start from the
opening message again. An `openingMode` written in `rules.json` stays, and a
`fengyue` card keeps opening on its page.

The record of what was pushed or pulled is in `.hearthroom/state.json`. Without
it, or when an older CLI wrote it, a missing file counts as never there, except
for an `opening.html` the older CLI already recorded. To keep the rules, the push
first reads them from the site, and stops before saving if it cannot.

## variables.json

Card variables are values the story keeps exact from turn to turn: affection,
money, an inventory, the current place, open quests. Every turn the model sees
their current values and your rules for them, and records what the story
changed; the chat page can draw them in a panel. Three files hold them:

| File | Holds |
|---|---|
| `variables.json` | how the values are written (`convention`) and their starting values (`data`) |
| `variables.md` | optional rules for the model: what each value means and what usually changes it |
| `panel.hbs` | optional panel skin: HTML and CSS written in Handlebars, drawn above the chat with the current values; leave it out for no panel |

```json
{
  "convention": "mvu",
  "data": {
    "affection": [50, "+1 to +3 when she is treated kindly, -5 when lied to"],
    "money": [120, "spent when buying, earned from quests"],
    "inventory": {"$meta": {"extensible": true}, "rope": 1},
    "place": "port"
  }
}
```

`convention` says how `data` is written:

- `mvu` (the SillyTavern MagVarUpdate form): a value may be written as
  `[value, "rule"]`, and the rule tells the model when and how that value
  changes. An object with `"$meta": {"extensible": true}` can gain and lose
  keys during the chat (`recursiveExtensible` opens every object below it
  too); `"$meta": {"required": ["key"]}` keeps those keys from being removed.
  A plain list is a list. To keep a two-item list whose second item is text
  from being read as `[value, "rule"]`, write it as `[["a", "b"], ""]`.
- `plain` (the default): `data` holds values only and every rule lives in
  `variables.md`. An empty object `{}` can gain keys during the chat; nothing
  else changes shape.

`pathRules` (optional) attaches a rule to a value by its path, such as
`"quests[0]": "done when the letter is delivered"`, where `data` cannot carry
it: a value inside a list, or any value on a `plain` card. `card pull` writes
it only for such rules.

Limits: `data` up to 16 KiB once normalized, nested at most 8 levels, at most
400 keys and 2 KiB per text value; `variables.md` up to 8 KiB; the rules
attached to values up to 8 KiB in total, each naming a value that exists;
`panel.hbs` up to 32 KiB. `card check` and `card push` check all of them
before anything is uploaded. The values travel with every turn, so keep them
to what the story needs to stay exact.

`assets/…` references in `variables.md` and `panel.hbs` are uploaded and
rewritten like those in other files.

The three files are pushed together as one section, replacing the card's
variables. `variables.md` and `panel.hbs` are not sent without
`variables.json`.

- A trial card has no variables unless the folder has `variables.json`.
- An owned card keeps its variables when the folder has no `variables.json`,
  like `lorebook.json`. To remove them, empty the file
  (leave it with no content) and push.
- `card pull` writes the files when the card has variables, in the form above
  (`mvu` when any value has its own rule, an object was opened with `$meta`
  or a key is required; otherwise `plain`), and removes them when it has none.

`card import` creates the files from a SillyTavern card's MagVarUpdate
initial variables (Lorebook entries marked `[InitVar]`, which then leave the
Lorebook), from an AI Fengyue card's variable panel (data skeleton, panel
skin and variable prompt), and from a RiliAI card's working memory (`memorySchema`
as `plain` variables plus `pathRules`, and `renderTemplate` rewritten into
`panel.hbs`).

## rating.json

Submitting a card for review on the community site needs a content rating.
The questionnaire follows Taiwan's game software rating (GSRR); the site
computes the rating from the answers. `hearthroom card rate` asks the questions
(or takes `--answers` from an agent) and writes this file;
`hearthroom card submit` sends the answers with the card.

Each new review submission must contain more than 3,000 counted characters, meaning a minimum of 3,001, across the
character definition and the content of enabled always-on Lorebook entries. The two parts contribute to one combined
total; neither has a separate minimum.

The count is based on Unicode letters and numbers after NFC normalization. English is counted by character, not by word.
Spaces, punctuation, symbols and emoji do not count. HTML tags, comments, script and style contents, template variables,
Markdown link destinations and images are excluded; readable link text counts. Markdown code blocks are not excluded as
a whole: their letters and numbers still count. Entry names and keywords, opening messages, example conversations,
custom instructions, disabled entries and entries that are not always on do not contribute to the minimum.

The service checks the actual version submitted for review. With the CLI, push local changes before submitting; unpushed
edits do not count. This rule applies to new review submissions and does not retroactively remove cards that are already
public. Meeting the character minimum does not guarantee review approval.

Public submissions, updates to published cards, and restoring `public` visibility require a portrait cover (`media.portrait` or the compatible `media.background` field) and at least one opening (`welcome.md`, a nonempty file in `openings/`, `prologue` in `card.json`, or `opening.html`), in addition to a name and character definition. Push local changes before submitting. Landscape and link-preview images remain optional, and `private` or `unlisted` cards can be saved without a portrait cover or opening.

Public submissions, updates to published cards, and restoring `public` visibility also require at least one platform preset category or play-style tag in `card.json` `tags` (run `hearthroom tags --preset` for valid display names; custom tags do not count). Cards already public without a preset tag remain listed until their next published update or public restoration.

```json
{
  "answers": {
    "version": 1,
    "topics": {"violence": "violence.bloody", "romance": "romance.dating"},
    "other": "other.none"
  },
  "rating": "PG15",
  "descriptors": ["violence", "romance"]
}
```

`answers` is the source: `version` is the questionnaire version, `topics` holds
one option id for each content type the card has (`{}` when none applies), and
`other` is required. `rating` (G, P, PG12, PG15 or R, low to high) and
`descriptors` are what the site computed when the file was written, kept for
reading. When the site changes the questionnaire it refuses older answers on
submit; run `card rate` again. `card check` reports a missing or malformed
file without failing. The file is not part of the card: `push` never sends it,
and the rating is attached to each review submission instead.

## Sections and sync

The provider stores a trial card in five sections. The CLI hashes the payload
it would send for each section and compares it with the hashes it stored after
the last push, so only changed sections are sent.

| Section | Built from |
|---|---|
| `card` | `card.json` (except `prologue` and `media`, which are resolved) + `definition.md` + `intro.md` |
| `welcome` | `welcome.md`, `openings/*.md`, `card.json.prologue` |
| `worldbook` | `lorebook.json` |
| `authorAsset` | `rules.json`, `card.css`, `opening.html` |
| `state` | `variables.json` + `variables.md` + `panel.hbs` |

## Push preflight and partial updates

`card push --dry-run` checks limits without uploading media, writing card
content or changing local state. It reports each display rule's replacement
size after URL rewriting in UTF-8 bytes, its limit and the bytes remaining.
JSON includes `push.rules[]` and `push.rulesTotal`. `card.css` and
`opening.html` are each checked against their own limit after URL
rewriting; `card check` measures `opening.html` with the URLs already recorded
in `.hearthroom/state.json`, and push measures it again with the final URLs.

Owned pushes write display rules before configuration text, openings and
Lorebook entries. If the rules are not confirmed as saved, the push stops
before writing those sections. A later section can still fail after the rules
have been saved, so a push is not an atomic whole-card update. Keep
`.hearthroom/state.json` to preserve resume progress. If a save result is
unknown, check the saved rules before pushing again; otherwise, correct the
reported problem and rerun the same command to resume.

If the provider assigns new media URLs only after upload, dry-run cannot
report exact rewritten sizes for content that uses those URLs. A real push
uploads the media and checks sizes before writing card content. Uploaded
media and its local resume progress may remain even if that check fails.

## .hearthroom/state.json

Written by the CLI. Keep this file when resuming an interrupted push: it links the
folder to its card and Lorebook and records completed batches, pending operations,
learned entry IDs, per-entry digests (`lorebookEntryHashes`), and the remote
Lorebook version (`lorebookVersion`). Removing it loses that link and may create
another card or Lorebook on the next push. It also contains section hashes, uploaded
asset digests and URLs, the media folder and the author-asset version. Share it only
with teammates who should update the same card; pending operations can contain card text.

Lorebook writes read the provider's limits from `/open/v1/worldbook/limits`.
The current provider allows 200 operations per request and 1000 entries per trial
card. Entry content limits are 4000 characters for Chinese, 6000 for Japanese and
Korean, and 12000 for English; a bound book's detail response provides its actual
`entryContentMax`. Providers without limit discovery use the published v1 limits.

A long entry without `matchOptions.groupId` or `groupOrder` is split for upload at
paragraph or sentence boundaries, with shared `groupId` and increasing `groupOrder`.
Joining the parts exactly restores the original text. Push reports the entry, limit
and number of parts; the first part updates its existing entry ID and later parts
reuse their saved IDs. Source files, including IDs and unsplit content, stay unchanged;
sync identities live in `.hearthroom/state.json`, which must stay with the folder.
Obsolete split parts are removed automatically. Other known removed entries require
`--prune`; unknown remote entries stay untouched and need explicit author cleanup.
Existing group settings are preserved, so an oversized author-grouped entry must
be shortened by its author. Grouped parts count separately toward the trial limit.


## Author history and offline preview

Cards can probe `sdk.history?.capabilities().available` (sandbox) or
`stage.history?.capabilities().available` (classic) before reading the complete
owned conversation through `history.list`. Continue every page at the same
revision, and treat stale, reset or unavailable results as unknown state rather
than empty history. `history.onChange` is independent of viewport mount/unmount
and returns an unsubscribe function. Only successful complete AI messages are
safe state checkpoints; optional content excludes thinking, streaming bodies
and moderation-withheld text.

Each history item includes `replyTo`. For an AI message with a verified link,
it is the opaque `id` of the player message it answers in the same conversation's
history. Player messages, openings and messages without a verified link return
`null`. Older messages and historical copies in a fork can also return `null`.
Treat that as an unknown relationship; do not infer one from adjacent items.
These opaque IDs differ from the raw message IDs in `/conversation/messages`.

| Operation | Effect on `replyTo` |
|---|---|
| Send | The AI item points to the new player item's `id`. |
| Regenerate or edit and resend | The replacement AI item points to the replacement player item's new `id`. |
| Manually edit an AI reply | The existing link stays the same. |
| Backward or delete | Re-read history after invalidation; retained links require the player item to still exist. |
| Resume paused agent preparation | The new AI item keeps the original player item's `id`. |

In `history.onChange`, `add` and `update` changes carry the currently verifiable
`replyTo`; `remove` changes carry `null`. Events invalidate cached history, so
re-read `history.list` at its current revision. An event's link is not a snapshot
of its older revision, and it can be `null` if either item has since disappeared.

The local preview injects synthetic messages and has no authenticated Provider
history. It does not prove complete live membership or cross-device change
handling; cards must keep a readable fallback when this capability is missing.
Verify actual delete, truncate and rewrite recovery through an isolated signed-in
browser against the candidate Provider and stage before publishing.

## Starting the selected opening

On the live host (classic and sandbox), before a conversation exists, omit the index to preserve the player's selected opening, including an author DLC opening:

```js
await sdk.archive.start()
const { openingSource } = await sdk.workshop.list()
```

`start(0)` explicitly selects the main opening; `start(1)` selects the first alternate. Starting creates a conversation without sending a player message or calling the model. Handle a rejected start before continuing. Classic currently provides `archive.start` only from the archive group; both modes provide `sdk.workshop.list()`. The existing `openingSource` identifies the recorded base index or `{kind: "workshop", workshopId, openingId}`; before a conversation exists it is `null`. The CLI's offline preview does not reproduce the live host's pending DLC selection. Edit author DLC Lorebook packages with the [Workshop JSON workflow](workshop.md#author-dlc-lorebook-packages). The `sdk.workshop.packs` API works in live conversations.

## Game cards

Classic and sandbox cards can declare `game` in `card.json`. A reviewer confirms game listings.
For a sandbox game, configure `hosting` in `card.json` and keep component pins in `hearthroom.lock.json` and game asset digests in
`assets/manifest.json`. See [Game cards with Hearthroom CLI](game.md).
