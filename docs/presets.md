# Prompt presets

`hearthroom preset check` checks the file structure, Hearthroom's `suki_` fields,
and platform slots locally. It accepts SillyTavern JSON, version 1 prompt packs,
and `hearthroom.st-preset.v1` documents. When a SillyTavern file has several
prompt order profiles, pass `--profile-id` to choose one. Arkolink evaluates full
compatibility at save time.

```sh
hearthroom preset check preset.json --json
hearthroom auth login --presets
hearthroom preset push preset.json --create --title "My preset"
hearthroom preset list
```

Preset access requires your consent on the first-party Hearthroom provider.
Existing sign-ins can get this access by signing in with `--presets`. For an
SSH workflow, start with `auth login --presets --no-wait` and finish with
`auth login --resume`. The CLI manages presets owned by your signed-in account.

A SillyTavern file goes through the same import preview and confirmation as the
website. This is the format to use for a new preset with `suki_` fields or
platform response slots. If the provider flags compatibility issues that need
choices, review its import preview in the web editor. Creating from a
Hearthroom document uses the native editor's rules.

## Export and edit

```sh
hearthroom preset pull "$PRESET_ID" --out tavern.json
hearthroom preset pull "$PRESET_ID" --format hearthroom --out edit.json --json
hearthroom preset check edit.json
hearthroom preset push edit.json --id "$PRESET_ID" --expected-version "$EXPORTED_VERSION"
```

The default export is the same SillyTavern JSON the website downloads.
`--format hearthroom` keeps the saved selection and reports the edit version
that matches the exported content. Use that version as `EXPORTED_VERSION` after editing the file.
A conflict means the preset changed since your export. Pull to a new file and
reconcile the edits before saving again. Both formats create a new output file
with private permissions.

Updating an already shared preset changes the content others can use or see
according to its current sharing settings. Use the web editor to manage sharing.

If the CLI cannot confirm a save, rerun the same command with the operation ID
it printed. Keep the same account, file and options so Arkolink can match the
original request.


## Hearthroom extension fields (`suki_*`)

Put top-level `suki_*` fields beside `prompts` in a SillyTavern preset (or
inside `data` for a version-1 prompt pack), and `suki_when` on individual
authored entries in `prompts[]`.

| Field | Placement | Type & default | Effect | Related macros |
| --- | --- | --- | --- | --- |
| `suki_response_slots` | Top-level (import) | `boolean`, `false` | Declares intent to expose player response preferences; compiled slots control the unlock | `{{writingStyleSlot}}`, `{{perspectiveSlot}}`, `{{lengthSlot}}`, `{{ruleSlot}}`, `{{turnInputInstructionSlot}}` |
| `suki_tool_reply` | Top-level (import) | `boolean`, `false` | Starts import with `selection.toolReply: true` to request `submit_reply` delivery | `{{toolReplySlot}}` |
| `suki_tool_reply_toggleable` | Top-level (import & native) | `boolean`, `false` | Lets players turn reply-tool delivery on or off per conversation; editable in the web preset editor | `{{toolReplySlot}}` |
| `suki_takeover_last_user_message` | Top-level (import) | `boolean`, `false` | Omits the current player message from sent history when placed in an active tail entry | `{{lastUserMessage}}` |
| `suki_material_roles` | Top-level (import) | `object`, omitted | Overrides roles for `personaDescription`, `charDescription`, `dialogueExamples`, `worldInfo`, `memory`, and `userHistory` | — |
| `suki_cache_bust` | Top-level (import & native) | `"off"` \| `"on_retry"` \| `"always"`, `"off"` | Rotates the prompt prefix on Hearthroom-enabled Gemini routes | — |
| `suki_cache_bust_toggleable` | Top-level (import & native) | `boolean`, `false` | Saved with the preset for future player toggle; author's mode applies during initial rollout | — |
| `suki_when` | `prompts[]` entry (import & native) | `object`, omitted | Includes an enabled authored entry only on matching turns (see below) | — |

See the [Hearthroom preset authoring reference](https://github.com/hearthroom/skills/blob/main/references/preset-authoring.md) for slot rules, material roles, card output-contract and custom-instructions handling, reply-tool delivery, and macro behavior.


## Conditional prompt entries

Add `suki_when` to an authored entry in `prompts[]` to include it only on
matching turns. The entry must also be enabled in the selected `prompt_order`.

```json
{
  "identifier": "short-history-guide",
  "role": "system",
  "content": "Introduce the setting through one concrete detail.",
  "suki_when": {
    "min_turn": 1,
    "max_turn": 2,
    "max_history_chars": 3000,
    "model_families": ["gemini"]
  }
}
```

All supplied conditions must match. Turn and history bounds are inclusive
integers. Turn 1 is the first user message, and swiping a reply keeps the same
turn number. History counts Unicode characters in prior messages loaded for
the request, including any opening message. The current user message is
excluded from that count. Use lowercase model families such as `gemini` or
an exact lowercase catalog family name. Omit `model_families` for all families.
An empty list matches none.

A missing `suki_when` or `{}` gives an enabled entry its usual behavior.
`suki_when` only evaluates turn count, prior history length, model family, and
effective reply preferences; it does not read card variables, preference notes,
or message text. `preset check` rejects malformed conditions and warns about
unknown keys. The CLI keeps the condition in both export formats and sends it
with create and revision requests.

To branch on the reply preferences effective on the current turn, use these
arrays in `suki_when`.

| Field | Values |
| --- | --- |
| `agencies` | `coauthor`, `protect` |
| `perspectives` | `card`, `first_user`, `second_user`, `third_limited`, `third_omniscient` |
| `lengths` | `auto`, `recommended`, `target` |
| `paces` | `natural`, `linger`, `advance` |
| `styles` | `default`, `guided`, `card`, `custom` |

Any value in an array can match. Every supplied field must match, including
turn, history, or model conditions on the same entry. An empty array matches
nothing. Use the names in the table. Saved `lines` and `assist` preferences
match `coauthor` and `protect` respectively. Saved `first_character` matches
`card`. Saved `plain`, `dialogue`, `descriptive`, and `vivid` match `default`.
Saved `brief`, `balanced`, and `detailed` match `target` at 300, 800, and 1500.

The optional integer bounds `min_length_target` and `max_length_target` are
inclusive. Either bound requires a target length, so `auto` and `recommended`
cannot match it. Targets use the same units as the reply preference (English
words or Chinese, Japanese, or Korean characters). For example,
`{"paces":["linger","natural"],"lengths":["target"],"max_length_target":800}`
matches either pace with a target of 800 or less.

Place preference-based entries after `chatHistory`. Changing a preference can
change the prompt prefix when a conditional entry appears before history.
`hearthroom preset check` and the import report warn about this placement and
keep the entry in place. Use all five reply preference slots if players should
be able to adjust agency, perspective, pace, and style while a custom preset is
bound. Card side contexts match the platform defaults.


## Choose a preset for a card

Use the card's UUID, the same ID accepted by `hearthroom play --role`.
Find your saved preset ID with `hearthroom preset list`.

```sh
hearthroom preset bind "$PRESET_ID" --role "$ROLE_ID"
hearthroom preset status --role "$ROLE_ID" --json
hearthroom preset unbind --role "$ROLE_ID"
```

The choice applies to new turns in all your conversations with that card.
Your bound preset follows its latest saved version. Run `unbind` before
playing to compare with the platform default. Switching presets does not
change a turn that has already started.

With `--json`, `source` is `custom`, `platform-default`, or `unavailable`.
For `custom`, `presetId` and `version` identify the content the card will
use now. `bindingVersion` tracks changes to the card's selection. If a save
conflicts or its result is uncertain, run `preset status` before trying again.
