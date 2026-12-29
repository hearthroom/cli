# Changelog

## 0.13.55

- Signed-in reviewers can use `review complaints` to find player reports, inspect the reported edition without images, claim cases, request another review, propose an action and close a group. Reopening, proposing and closing require `--yes` to submit.
- `card pull` no longer writes the provider's `roomFunding.personal` field into `card.json`, so a pulled card passes `card check` and pushes back.

## 0.13.53

- Check GLB models, VRM avatars, KTX2 textures, Radiance HDR environments and uncompressed Unity Web `.data` files before uploading them. Run `media manifest`, `game check` or `card push --dry-run` to catch missing, invalid or oversized files. The 100 MiB limit per file applies to both the media library and public GitHub repositories pinned to a commit.
- The new `workshop delete` command requires `--confirm` and the versions you reviewed with `workshop get`. Pass `--expected-revision` and `--published-version` (0 if unpublished). For a private universal extension, use `workshop get --universal` and pass `--universal-revision` in place of both version flags.
- `models` shows estimated credits per turn and `card push` shows estimated credits per context call when available. Actual charges depend on usage.

## 0.13.52

- `card check` no longer warns that multiplayer rooms are not open: cards can use `sdk.room` now.
- `hearthroom docs stage rooms` prints the multiplayer room guide, and `docs stage` finds single functions such as `sdk.room.create`.
- `card check` accepts a `roomFunding` declaration on a card without AI contexts, so a messages-only card can open rooms.
- The card folder and context guides describe `roomFunding` and `room`.

## 0.13.51

- `game preview --players <n>` opens a card in a local multiplayer room with 2 to 32 simulated players. Credits, rate limits and content rules are not simulated; check those with an unlisted card.
- `card.json` accepts `roomFunding` and `contexts/<id>.json` accepts `room`, which declare how a multiplayer room pays for its AI replies. `card check` and `card push` report a bad declaration before any upload, and `card pull` writes the setting back.
- `component pack`, `component add` and `game check` accept components that need multiplayer rooms (`"capabilities": ["rooms"]`).

## 0.13.50

- `play`: interrupting a turn before its reply starts arriving names that turn, so a stop that reaches the server late no longer ends the next reply.

## 0.13.49

- `hearthroom docs stage` prints the Stage API offline: every function, event, error and limit a card can use on the chat page. Give it a topic (`saves`), a function (`sdk.save.set`) or an event (`message:done`); `--all` prints everything, and `--json` works too.
- `card check` warns when a script uses a function that is not open to cards yet.
- `card init` and `card import` mention the Stage API in the `AGENTS.md` they write.

## 0.13.48

- `card push`, its `--dry-run` and `card check` say that the display rules are cleared when `rules.json` has an empty `rules` list and still holds page settings. They were cleared without a message.
- Messages about keeping or clearing `rules.json` name the page settings as well as the display rules.
- `card push --dry-run` on an owned card lists only the sections that changed, and the ones it would skip. It listed every section in the folder.
- After a push clears the opening page or `rules.json`, a card that opened on its page starts from its opening message again, when it has one and no page or opening choice is left.
- `card visibility set public` on a card that is already public says so and changes nothing. It answered "review_required" for some public cards, although nothing was wrong with them.
- When a card does need a review first, `card visibility set public` says why and what to run next.
- For a card entered in an event, `card visibility set` and `card submit` explain what the event holds back. They showed only the error code.
- `card submit` no longer asks for a second submission after it finishes one that an older version started. The second one was not needed.

## 0.13.47

- A card submitted with `card submit` gets its public access record when it is approved, like one submitted on the website. Earlier versions left the record out. Those cards were public all the same, but `card visibility set public` answered "review_required" for them.
- Corrected after release: those cards do not have to be submitted again. If you made one private or link-only and did not change it, `card visibility set public` makes it public again.
- `card submit` starts a new submission when the site never received the earlier one or has closed it. It used to repeat the old one.
- When the site refuses a submission because of the card's visibility and says what to do next, `card submit` shows that sentence instead of the raw reply.

## 0.13.46

- `card push` no longer clears the card's display rules, page mode and card format when the folder never had a `rules.json`. A folder with only `card.css` used to replace them with empty ones. They are now read from the site and kept, and the push stops if they cannot be read.
- `rules.json`, `card.css` and `opening.html` follow one rule on owned and trial cards. A file the folder never had is kept on the site. A file that is empty, or was removed after this folder pushed or pulled it, is cleared. The push says which happened, and `card push --dry-run` lists what would be cleared. `card check` lists the files it can tell from the folder alone. Removals made before this version are not recorded, so those rules and styles are kept.
- A folder with only `opening.html` sends its opening page. The images were uploaded, but the page was left out without a message.
- `card push --create` with local pictures no longer carries over which author files the previous card had.
- Installing a component version that Hearthroom has withdrawn says that it is not available and suggests another version or component.

## 0.13.45

- `card push` names the models in `model.prefer` that are no longer available or not in the model list, for the card and for each context, and says which model new players get instead. The push still saves everything.
- When the platform refuses a context because of its models, `card push` says whether to change `model.prefer` or to push again later.

## 0.13.44

- A card made by `game init` can be pushed as it is. Its context preset had no prompts, and the platform refused the card with "preset invalid". For a card made earlier, `game check` shows what to put in `contexts/starter.preset.json`.
- `game check` checks the preset of every context, and `card push` says what is wrong when the platform refuses one.

## 0.13.43

- The official and community copies of a component now stand in for each other. A card with `community/game-core` can install components that ask for `official/game-core`, and the other way round. The copy in the card stays, and moves to a newer version of its own source when a component needs one.
- `component update` works on cards whose engine was published against the community core. It also updates components that others depend on, to the newest version that fits all of them, and lists what changed.
- `component add` with the other source's copy, such as `component add community/game-core`, replaces the one in the card. Asset keys and the other components stay as they are.
- `component add` and `component update` stop before a component changes the format of players' saves. Add `--accept-save-format` to continue.
- `component search` says when there are more components than it lists.
- `game preview` answers `sdk.save.version()` and the `ifVersion` option of `save.set()` and `save.remove()`, so a card can try its handling of `OUTDATED` before pushing. `?saveGuard=off` behaves like a host without them.

## 0.13.42

- The component library is open to everyone. Searching the official and community sources, installing from them and running `game init` need no account; other sources need a sign-in. A component that does not exist is reported as not found, without mentioning a test list.
- Installing from a source you added reads its tag, index and manifest straight from GitHub and checks them there. The site is only asked whether you added the source, whether the source or that commit is blocked, and whether your account allows adult content; without an answer nothing is installed. A license has to be an SPDX ID. After changing a repository's name or owner on GitHub, add the source again at its new address. Blocked sources are now marked in `component source ls`.
- When GitHub's request limit is reached, the message says when to try again. Set `GITHUB_TOKEN` to your own GitHub token for a higher limit; it is sent to GitHub's API only.
- An expired sign-in no longer stops commands that read the official and community sources, and `component guide` reports a refused request instead of showing a recipe in its place.
- `component pack` prints the source link at its new address, `/components/sources/gh/`. `component source add` accepts both the new and the old address.
- `card submit` prints the site's notice when there is one, such as a card marked as a game that was submitted as an ordinary card.
- Component commands say when to try again after too many requests, and `component search` warns when part of the results could not be read.
- `game preview` answers `sdk.workshop.dlc` with three sample author DLC, or the ones in `preview/game-dlc.json`, so a card can try its own DLC switches before pushing. `set()` needs a player click, runs `beforeReload` first and reloads the page once for display content. The list used to be empty.

## 0.13.41

- Reviewers can put a claimed card on hold with `review hold`, and release any hold, including another reviewer's, with `review unhold`. Releasing someone else's hold needs a reason, and that reviewer is notified.
- `card check` warns when a sandbox display rule has a `<style>` or `</style>` tag inside `<script>`: the play page removes it before the script runs, so the card can fail to start. Create the element with `document.createElement("style")` instead.
- When the game component catalog answers "not found" because games are open to a test list only, the message says so: sign in first, or this account is not on the list.

## 0.13.40

- The built-in mock replies of `game preview` take the next option of a list, and the next number of a bounded integer, each time a context uses the same tool. They always took the first, so a game stopped once its rules no longer allowed that choice.

## 0.13.39

- `game preview` runs the shared event stream: `sdk.channel.append`, `checkpoint`, `restore`, `unpin` and `sdk.context.drop`. A context declared with `history: { "from": "channel" }` gets the events it may see, and `sdk.context.list` shows what each seat was sent, so a card with several seats can be checked before pushing.
- `game preview` offers `sdk.context.showRunning` and `sdk.workshop.dlc`, so a card that calls them no longer fails in preview only. The preview has no DLC: `dlc.list()` returns an empty list, and `dlc.set()` is refused with `HOST_DENIED`.
- `game preview` stops and names the file when `contexts/` holds broken JSON, or when a context reading the event stream lacks `select.audience` or a `render` with `{{text}}`. It used to ignore that folder.
- `game preview` treats a mock reply of only `{"status": "failed"}` as a failed call. It used to answer as if the call had succeeded.

## 0.13.38

- `card check` knows the sandbox page's current SDK, including `sdk.context.showRunning` and `sdk.workshop.dlc`. It no longer reports the nested `sdk.workshop.dlc.*` and `sdk.workshop.packs.*` calls as missing; a misspelled one is still an error.

## 0.13.37

- `review new originality <submissionId>` shows signed-in reviewers which cards by other authors overlap a claimed new card, with the overlapping passages quoted. Its output has the same fields as `review originality`.
- When a signed-in reviewer runs a command meant for the automated reviewer (`403 review_agent_only`), the error names the command to use instead, or says that there is none.

## 0.13.4 (unreleased)

- Opening pages larger than 512 KiB and up to 100 MB: `card push` sends them on their own after the display rules (only when the page changed), and `card pull` reads them in full instead of writing an empty `opening.html`. When the provider can no longer supply the page, pull keeps the local file and warns. Removing `opening.html` from a folder that pushed or pulled the page now removes it from the card on providers that support clearing (older ones leave it, as before); an empty file clears it as before. Pull no longer deletes `opening.html` when the card's display rules could not be read. Pages up to 512 KiB travel as they did, and the size limit still follows the platform contract.
- `card check` and `card push` stop on an `opening.html` over the platform's opening page limit (100,000,000 UTF-8 bytes) after `assets/…` references are rewritten; push stops before writing card content (and, for a page without `assets/` references, before any upload). The message gives the size, the limit (separate from `card.css`'s) and the fix: upload images and scripts with `hearthroom media upload` or put them under `assets/`, and reference them by URL. When the provider itself refuses the opening page, push shows the same explanation after its response, and `--json` keeps the provider's code and detail.

## 0.13.3 (unreleased)

- `review originality`, `review author`, `review author-cards`, `review card` and `review author-note` give the card-review key the evidence a human reviewer sees: overlap with other authors' cards with the matching passages, the author's history and pace, the author's other cards with how much of this setting each shares, a card's live version, and a private note per author (`--set` or `--file`, plain text). Every review command except `report` uses `HEARTHROOM_REVIEW_KEY`.

## 0.13.55

- Signed-in reviewers can use `review complaints` to find player reports, inspect the reported edition without images, claim cases, request another review, propose an action and close a group. Reopening, proposing and closing require `--yes` to submit.
- `search` no longer prints a card's total length; its card stats column shows the retention rate once enough players qualify. `card view` lists the setting length, Lorebook entries and display rules instead of a total, and no opening count.
- `card preview` keeps a display rule's `targets`, so a rule limited to AI, user or system messages stays off the others, as on the play page.
- `play --help` describes `--model` the way the provider applies it: the flag sets the model for that turn only; without it a turn uses the card's saved model for the account, else the provider default. The earlier sentence said an omitted `--model` kept the previous model.
- `card preview` runs a rule's `<script src="assets/…">` (classic or module) instead of skipping it: the preview inlines the file after every inline script, in rule order, as the play page runs it. On the play page it still loads asynchronously from the media library. `--check` lists these files in findings.json as `externalScriptsInlined`.
- `card preview` uses the newest cached sandbox shell when the site cannot be reached, and prints the date of that copy; an HTTP answer that is not the shell is still an error. `--check` writes the shell's source (fetched, cache, offline-cache, local) to findings.json, and `--json` prints it as `shellSource`.
- `lorebook build` and `lorebook check` stop on a second frontmatter block in one file (naming the file and line) instead of merging it into the first entry's content. Subfolders under `worldbook/` are read; files and folders starting with `_` are skipped. Quotes around `name`, `id` and `category` are dropped, and an entry built earlier with a quoted name keeps its Lorebook entry.
- Card variables: `variables.json` (starting values, in the MagVarUpdate `[value, "rule"]` form or as plain values), `variables.md` (rules for the model) and `panel.hbs` (panel skin) are pushed as the card's variables and written by `card pull`. A trial card without `variables.json` has none; an owned card keeps its variables until the file is emptied. `card check` and `card push` check the limits before uploading. `card import` turns SillyTavern `[InitVar]` Lorebook entries (JSON or JSON5) and an AI Fengyue variable panel into these files.
- `card push` accepts `cardFormat: fengyue`, which `card import` writes for AI Fengyue cards.
- `rules.json` `openingMode`: `greeting` (the opening message starts the chat; a tapped opening choice fills the input) or `page` (the player starts from `opening.html` and the choices; a tapped choice is sent, and `welcome.md` may be empty). `card import` writes `page` for AI Fengyue cards; `card pull` writes it when it differs from the default for the card's format. What a tapped choice does no longer depends on `cardFormat`.
- `opening.html`: an opening page shown above the opening of every new chat (never sent to the model), pushed with `rules.json` and written by `card pull`. `card import` writes it from an AI Fengyue card's detailed introduction, and `cardFormat` accepts `fengyue`. A card with opening choices or an opening page may push an empty `welcome.md`.
- `card import` reads AI Fengyue exports (the JSON from the editor's export button), whatever key names that export used: prompt, prefix and suffix text, summary, opening choices, Lorebook, regex rules and built-in CSS land in the folder, and every Fengyue feature without a destination is listed in the report.
- Display rules keep their message targets (AI, user, system) through `card pull` and `card push`.
- `media generate --image <library URL or path>` sends reference images so a character keeps the same face, hair and outfit across images; `media models` lists how many each model takes (REFS). References cost nothing extra.

## 0.10.2 (2026-10-22)

- Disabled Lorebook entries are preserved on push, including their enabled state, matching options and groups.
- Deleting locally removed Lorebook entries from an owned card requires --prune; push lists planned deletions when the flag is absent.

## 0.10.1 (2026-10-21)

- Large Lorebooks follow the provider's operation limit and save progress after each batch; rerunning an interrupted push reuses its card and Lorebook.
- Long entries without author group settings are split without losing whitespace or punctuation; the CLI reports each grouped entry before writing.
- `card push --create` requests a private card. Private and unlisted access are explained separately in the manual.
- Trial pushes check the provider's entry limit before uploading; larger cards can use `--create`.
- Unknown batch outcomes are reconciled with the provider before new entries are sent again.
