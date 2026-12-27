# Workshop extensions

`hearthroom workshop` manages extensions through the connected Provider's
existing `/open/v1/workshop/*` API. Sign in with `hearthroom auth login` first.
Reads require `role.read`; writes require `role.write`.

The Provider derives the extension kind from original ownership:

- **Author DLC** (`kind: "dlc"`): original authors can supply openings,
  response formatting rules and Lorebook entries.
- **Player extensions** (`kind: "lorebook"`): other creators can supply
  Lorebook entries only. They cannot read or replace the original agent
  configuration's private instructions, rules or Lorebook.

Each author DLC can have up to **5,000 always-included characters**. Each player
extension can have up to **1,500**, including private and universal extensions.
Both limits count Unicode code points in enabled entries. Triggered entries use the same recall pool as other Lorebook entries and add content;
they do not replace original entries. The original author's opt-in is closed
by default. Original authors can publish or unpublish their own DLC directly.
Player drafts are private until the player grants the original author permission
to review them in the site editor. The original author decides which player
extensions appear in the Workshop. Existing users can keep using an extension
after consent is withdrawn. Private universal extensions are created and added
from the site. The CLI works with extensions tied to a particular card.

For author DLC, the source card's language sets the limit for each Lorebook
entry. Chinese allows 15,000 Unicode code points, Japanese and Korean allow
22,500, and English allows 45,000. Run `hearthroom workshop get <workshopId> --json`
to read the applicable limit in `card.entryContentMax`. If update or publish
returns `entry_content_limit`, check `detail.max` and shorten or split the entry.
An enabled entry longer than 5,000 characters must use triggered recall.

An original author can set `"defaultAttach": true` in a DLC draft. Publishing
the draft adds it to eligible new conversations. Eligible existing saves apply
it starting with their next message. A one-time notice lets players turn off the
additions in an existing save. Each conversation keeps the player's off choices.
Higher ratings require Hearthroom adult confirmation. Always-included content
can increase per-turn credits.

The original author can test published defaults on a private card or saved
source draft. A trial launched from the DLC editor uses the saved DLC draft.
Its on/off choice applies to that trial conversation.

One agent configuration's default DLC can total up to 3,000 Lorebook entries
and 1 MiB of sealed JSON. A publication over either limit returns
`default_attach_limit` with `detail.actual`, `detail.max` and `detail.unit`.
Omitting `defaultAttach` keeps the draft's saved value. Set it to `false` and
publish to stop adding this DLC by default.

## Create, edit and publish

Use the Provider's role UUID for `<roleId>`, and the returned Workshop UUID for
`<workshopId>`. `workshop list` lists your own drafts and publications, including
their server-derived `kind` and state.

```sh
hearthroom workshop list --json
hearthroom workshop create <roleId> --operation-id <create-intent> --json
hearthroom workshop get <workshopId> --json > extension.json
# Edit extension.json. Keep its workshopId and revision unchanged.
hearthroom workshop update <workshopId> --file extension.json \
  --expected-revision <draft-revision> --operation-id <save-intent> --json
# For your own author DLC:
hearthroom workshop publish <workshopId> \
  --expected-revision <saved-revision> --operation-id <publish-intent> --json
```

Choose a new operation token (1–100 UTF-8 bytes) for each intent and retain it
with the request. To retry after a lost response, reuse the **same token,
revision and content**. Do not reuse a token for a changed request. A stale
revision is an error: read the latest draft, reconcile your edits and submit
a new intent. The CLI does not silently retry writes or overwrite conflicts.

`update` replaces the entire editable draft, rather than patching individual
fields. Omitted fields are cleared, with a compatibility exception for existing DLC package settings described below. It accepts the JSON from `get`, forwards
only editable extension fields, and checks that the saved identity and revision
match the command. Read-only `kind`, `card`, `published` and
`changedSincePublish` metadata is ignored. Unknown fields are rejected.

Editable fields are `name`, `summary`, `readme`, `coverUrl`, `rating`,
`ratingAnswers`, `worldbook`, `rules`, `opening`, `updateNote`, `lorePacks`, `scriptCanSwitchPacks`, and `defaultAttach`. A minimal
player extension payload can be:

```json
{
  "name": "The port district",
  "summary": "Locations for a fictional coastal city.",
  "rating": "G",
  "worldbook": [
    {
      "id": "port",
      "name": "Port",
      "content": "A bell marks the tide at the port.",
      "keywords": ["port"],
      "enabled": true,
      "mode": "triggered"
    }
  ]
}
```

Player extensions omit `rules` and `opening`; the empty structures returned
by `get` are also accepted. Author DLC can use the Provider's `rules` and
`opening` DTOs. Local media paths are not uploaded or rewritten by these
commands; use already-hosted URLs owned by the signed-in creator.

Publication returns the Provider receipt. Community-site projection is
asynchronous; this receipt alone does not prove the item is visible there.

## Unpublish

```sh
hearthroom workshop get <workshopId> --json
hearthroom workshop unpublish <workshopId> \
  --expected-revision <current-draft-revision> --operation-id <unpublish-intent> --json
```

This withdraws the publication while retaining the draft. It does not delete
the original agent configuration or rewrite past conversations.

## Delete your extension

Run `hearthroom workshop get <workshopId> --json` and verify the name. Use
`revision` and `published.version` from that response. Use 0 for the published
version when `published` is null.

```sh
hearthroom workshop delete <workshopId> --expected-revision <revision> --published-version <version> --confirm --json
```

Deletion permanently removes your draft from editing and stops new installs.
Community listings update asynchronously. Existing saves and players who
already acquired the extension retain access. If the version changed, read
the draft again and review it before deciding whether to delete it.

For a private universal extension, read its name and revision using
`hearthroom workshop get <workshopId> --universal --json`. With `chat.play`,
use `hearthroom workshop delete <workshopId> --universal-revision <revision> --confirm`.
Existing saves retain the entries. New saves no longer inherit them.

## Original-author opt-in

```sh
hearthroom workshop policy <roleId> --json
hearthroom workshop policy-set <roleId> --allow-new=true \
  --expected-revision <policy-revision> --json
```

Only the original author can change policy. Use `--allow-new=false` to close
it. A missing policy has revision zero and is closed; zero is valid for the
first policy write. Policy revisions and draft revisions are separate.

All commands accept `--json`. Human output uses the same readable JSON DTOs,
so its identity, revision and validation results remain visible.

## Author DLC Lorebook packages

Use `workshop get --json` to edit your own author DLC. Each DLC accepts up to
10,000 packages. Each `lorePacks` item has
a stable UUID `id`, a unique `name` (up to 12 characters), an optional
`description` (up to 24), and a `defaultEnabled` boolean. Players can see package
names and descriptions. Set an entry's `packId` to put it in a package. An entry
without a `packId` follows the DLC's switch. Move entries together by editing
their `packId` values in one draft update.

Keep package UUIDs when changing names or descriptions. When removing a package,
remove its `packId` from the affected entries in the same update. Pass
`lorePacks: []` to clear all packages. Older update files that omit `lorePacks`
preserve package assignments on entries with matching IDs. Publish the saved
draft to make changes available in play.

Set `scriptCanSwitchPacks: true` to let the card's own script change the package
selection for the current conversation. The setting defaults to off. Most Lorebook
entries should use trigger words to keep the always-included context small.

## Switching author DLC from the card

A card's own script can list its author's published DLC and turn one on or off
when the player clicks, with `sdk.workshop.dlc` in the sandbox or
`window.stage.workshop.dlc` on the classic page. Player extensions are not listed.

```js
const { items, canChange } = await sdk.workshop.dlc.list()

button.onclick = async () => {
  await sdk.workshop.dlc.set(workshopId, true, {
    beforeReload: () => sdk.save.set('resume', currentScreen()),
  })
}
```

During a conversation the switch changes only that conversation. Lorebook entries
apply from the next message. A DLC with display content reloads the card page once,
so `beforeReload` must save the player's place within 5 seconds; otherwise nothing
changes. Openings only matter before a conversation starts.

The local preview answers both calls with samples; see
[Trying the author DLC switches](game.md#trying-the-author-dlc-switches).
