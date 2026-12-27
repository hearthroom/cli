# Card contexts

A context is a separate model conversation a card declares next to the chat itself, which scripts call `main`. Each context has its own history, private preset, Lorebooks and tools, and may pin a model family. Use one when a part of the card must reason only from what it is handed (a faction, a character, a referee) or must answer in its own format. Players see each context the card has used as a tab beside `main` (the main tab's player-facing name is "主對話" in Traditional Chinese); its output never enters `main` unless your script sends it there.

This page covers the declaration, the preflight and how a call is charged. How a script runs a context, chooses its model, quotes a price, opens a batch and shares one event stream is in the Stage API: [Several AIs in one card](https://sukisuki.ai/en/developers/stage/contexts), [Models and cost of a context](https://sukisuki.ai/en/developers/stage/context-models) and [One event stream for several AIs](https://sukisuki.ai/en/developers/stage/channel), or `hearthroom docs stage contexts`, `context-models` and `channel`. Declaration files (`contexts/<id>.json`, the preset file, named Lorebooks) are described in the [card folder guide](card-folder.md#contexts-and-named-lorebooks).

Contexts need a provider that has turned them on. Until then, push refuses a card that declares them, and `sdk.capabilities().contexts` is `false` in the card. Only sandbox chat pages have `sdk.context`. There is no tool-protocol server for this feature: external agents use the CLI and the public skills.

## Check before you push

`hearthroom card push` calls the author-only preflight `POST /open/v1/role/context-preflight` (scope `role.write`) before it uploads anything. The provider compiles each preset and returns the fixed-prefix size, included materials and expected credits per call. If the fixed material plus `maxOutputTokens` exceeds `contextBudget`, the check fails without trimming anything.

Both `card push --dry-run` and `card push` show the provider's estimate. For example, “about 8 credits per call” means actual usage can cost more or less than 8 credits. If the provider omits the estimate or returns `null`, the CLI shows “estimate unavailable”. Zero is a valid estimate.

With `--json`, read `push.contextQuotes[].expectedCharge` for the estimate. The existing `maxCharge`, `requestMaxCharge` and `compactionMaxCharge` fields describe budget calculations. Keep them separate from the estimate and the final charge. Workshop drafts use `POST /open/v1/workshop/context-preflight` through `hearthroom workshop update`, which includes the original quotes in `contextPreflight.contextQuotes`.

An author's tool can check the platform switch before it writes anything: `POST /open/v1/role/context-preflight` with `{"fields":{"contexts":[]}}` answers `200` when contexts are on, and `400` with `message: "card_contexts_disabled"` when they are off. It needs a signed-in author with the `role.write` scope. No card is needed, and nothing is saved or charged. Inside a card, use `sdk.capabilities().contexts`.

## How a call is charged

A context call ends and is billed the way a main turn on the same model is. The final charge follows actual usage, including any compaction that ran. Prices are the main chat's for the same model and time; an off-peak price is fixed when the call is admitted.

- A clean finish with thinking but no answer ends `interrupted`. A reply the output limit cuts off before any visible text is free.
- When the model finishes normally with no text and no tool call—including on a call that forced a tool—it shares the player's daily free blank replies (resetting at 04:00 UTC+8 across main chat and context calls, reported in `blankReply`); once the day's free replies are used, later empty replies are charged.
- A stop before any thinking or text appears is free. After that it bills the output written so far and the input, estimated from recent calls when the model has not reported it. A call that ends at its output limit bills any reported output above that limit at the limit. A failure whose usage report is cut short bills what streamed, by the platform's count.
- A call that produces nothing for 2 minutes, before its first content or between two pieces, is stopped.

A call that forced a tool and got plain text, a different tool or several calls ends `failed` with `reasonCode: "forced_tool_missing"` and is charged for what the model used. An empty reply ends the same way and follows the daily free blank-reply rule above. Other outcomes follow `charged`. Each retry is a new call with its own charge.

One exception: when the context does not set `stream: true` and the whole reply is exactly the chosen tool's arguments as JSON, optionally in one code fence, it is taken as the tool call: `status: "complete"`, a valid `toolCall`, empty `text` and the normal charge. The tool's schema must have a required field and the reply may use only declared top-level fields. When the request carried several tools, only `{"name": <tool>, "arguments": {…}}` is taken.

To recommend a default model or series for the card or a context, set `model.prefer` (1–5 `modelId` or series names from `hearthroom models --author`, never lane codes) in `card.json` or `contexts/<id>.json`. When the player changes the card's model, contexts that follow the card change with it; a model the player chose for one context stays. `model.family` restricts a context to one public model family.

## History and who assembles it

A context's preset is a complete copy of the custom preset feature: the same document, compiler and node placement. As in a custom preset, inserting text by depth inside the history is not supported.

| `history` | Behavior |
| --- | --- |
| `append` | History grows; the platform compacts it when needed (charged at the standard rate) |
| `none` | Every call stands alone; records are kept but not sent back |
| `window` | Recent turns kept; older turns dropped in one large step, never summarized |
| `{ "from": "channel", ... }` | History comes from the card's shared event stream, filtered for this context (below). Requires `assembly: "platform"`; never compacted, and a call that no longer fits is refused before spending |

### Shared event stream

A game with several seats (werewolf, a board game) gives each seat its own context, and every seat should follow one shared record while seeing only its part. Instead of assembling that per seat, the script writes what happens to the conversation's event stream and each seat's declaration says what it can see:

```json
{ "id": "seat", "name": "Seat", "history": { "from": "channel", "select": { "audience": ["all", "wolves"], "kinds": ["speech", "vote", "night"] }, "render": "{{speaker}}: {{text}}", "fold": { "marker": "dawn" } } }
```

- `select.audience` (1–16 tags) picks events sharing at least one tag; `select.kinds` (up to 32) narrows them by kind. `render` (required, at most 512 bytes) formats each event from `{{speaker}}`, `{{text}}` and `{{kind}}`, and must contain `{{text}}`. With `fold.marker`, an event of that kind removes the earlier events its audience covers, such as a dawn summary replacing the night's details.
- Each `run` adds the events written since that context's previous call, followed by `vars` (an empty `{}` is left out, unless there are no new events either, in which case the turn is `{}`). Earlier turns stay byte for byte the same, so the prefix cache keeps hitting.
- Content is kept only while something still reaches it: the current position, a checkpoint, or a regenerate that can still be restored. Unpinning deletes only what that checkpoint alone reached; deleting the conversation deletes everything. Rewinding or regenerating `main` moves the stream back to before that turn; an event written while `main` is still replying belongs to that turn.

`assembly: "platform"` is the default: the platform assembles history and keeps the prefix cache stable for that context. `assembly: "client"` is for CLI-pushed cards that assemble their own prompt: every `run` carries `messages` (1–1,000 entries of role `user` or `assistant`, at most 1 MiB, the last a non-empty `user`). The platform still adds the preset, Lorebooks, tools and its safety text on the server (and the player's persona by default), but it does not compact; a request that does not fit is refused before spending. Cache hits then depend on your script only appending.

What the player's own settings add to `main` (response preferences, standing instructions, notebook, card values, custom system prompt) never enters a context; pass what it needs as `vars`.

By default a context also gets the player's persona. Set `"playerPersona": "omit"` in its declaration to leave the persona out and keep only the player's name; the platform's safety text stays either way. `include` or omitting the field keeps the default.

A context that only needs a quick, structured answer can set `"thinking": "off"`. On a model whose thinking can be turned off, the call runs without it, which is faster and leaves the whole `maxOutputTokens` for the reply. A model that decides on its own whether to think keeps doing so, and the platform adds room for that thinking on top of `maxOutputTokens`. A context with tools turns thinking off only on models where forced tool calls were measured with thinking off; elsewhere it keeps the default. `default` or omitting the field keeps the model's own setting.

Each context also gets a platform-owned voice guide in its cache-stable pre-history prefix (counted in preflight and quotes, never written into presets or pulled files). Set `"voice"` to `"dialogue"` (default when omitted, for natural spoken lines, table talk, quips, NPC replies, and judge verdicts without altering JSON or tool parameters), `"narrative"` (uses `main`'s default prose writing guide), or `"none"` (pure compute/JSON with zero voice tokens). Put `{{voiceSlot}}` in the context's preset to place the voice guide at a specific spot (preferably before `chatHistory` to preserve prefix caching; expands to an empty string for `"none"` or when `{{writingStyleSlot}}` is used); omit it to use the default pre-history slot. If the context's preset declares `{{writingStyleSlot}}`, the platform skips voice injection automatically.

A context's `input.schema` uses the same JSON Schema subset as card tools, with cost caps that preflight enforces: at most 1,024 regular-expression instructions in total, 32 non-string `enum`/`const` values, 1,024 string `enum` values, and schema nodes plus `required` keys within min(256, 768 ÷ `maxBytes` in KiB), which is 48 at 16 KiB and 12 at 64 KiB. Numbers in tool arguments and schemas are at most 64 characters, with exponents in float64 range.

`include` lets a context read visible dialogue text from `main` (`{"from":"main","turns":4}`) or from another context (`{"from":"id","instance":"key","entries":4}`). It never carries a preset, a Lorebook or a summary.

`"main": {"assembly": "client"}` in `card.json` applies the same idea to the chat itself. Register `sdk.main.onCompose(text => messages)`; the host asks it on every send. Regenerate reuses the frozen messages, Continue is not offered, and Agent and world modes are refused before spending. The platform guarantees prefix-cache stability only for platform assembly.

## Who covers AI credits in a multiplayer room

Single play ignores this section. In a room, a context can be called only when its declaration has `room`:

| `room` | Meaning |
|---|---|
| `{"role": "shared"}` | Covered the way the room chose. Add `"allowTakeover": true` if it may play for a member who left. |
| `{"role": "personal", "optional": true}` | One member asks, covers the credits, and alone reads the answer. Needs `"history": "none"` and no `include`. |

`roomFunding` in `card.json` says who may cover the AI credits of its shared contexts:

```json
"roomFunding": { "modes": ["host", "split"], "spendingShown": "after_room" }
```

- `modes`: `"host"` lets one member cover shared AI credits for everyone; `"split"` lets participating members split them. List one or both.
- `spendingShown`: `"after_room"` (default) lists the charges once the room ends, `"each_call"` as they happen. The times of single charges tell everyone who just acted, so keep the default for games with hidden actions.
- `seated` (`true` or `false`): set `true` for cards with assigned seats.
- `freeFallback` (`"skip"` or `"custom"`): `"custom"` lets the card handle play without shared AI.

`host`, `split` and `personal` are all open (`triggered` is accepted and reserved). A messages-only card with no `contexts/` may still declare `roomFunding.modes` to open rooms on the site. When a card declares contexts and uses `host` or `split` room funding, at least one context must declare `"room": {"role": "shared"}`, and every `personal` (or `triggered`) context must still declare `"optional": true` so the game can be finished even if members skip personal calls; otherwise room funding is not enabled and `card check` reports it. Leaving `roomFunding` out of a push keeps the saved setting; write `"roomFunding": {}` to clear it.

## Tools

A context may list only the card tools declared by the same source: the card's own, or a DLC's own tools. See [Card tools](card-tools.md) for declarations and schemas.

## Hidden contexts and what stays private

`visible: false` hides the tab's contents and its export from the player. Call counts and credits still show. This is not secrecy: your script reads the recorded outputs and so can anyone with browser developer tools. Nothing on the page can list a declaration, preset, Lorebook name or entry, but any output a player sees can be copied, and prompt injection can try to draw private material out of any model. Keep high-value private material out of any context with `playerLore: "allow"`.

## Workshop

An author's DLC may declare contexts bound to its own Lorebook entries and its own tools; a player extension may not. A DLC context runs only while that DLC is enabled in the conversation. Pass `source: workshopId` for it.
