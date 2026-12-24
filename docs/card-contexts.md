# Card contexts

A context is a separate model conversation a card declares next to the chat itself, which scripts call `main`. Each context has its own history, private preset, Lorebooks and tools, and may pin a model family. Use one when a part of the card must reason only from what it is handed (a faction, a character, a referee) or must answer in its own format. Players see each context the card has used as a tab beside `main` (the main tab's player-facing name is "主對話" in Traditional Chinese); its output never enters `main` unless your script sends it there.

This page covers running contexts from the chat page and what the CLI does for them. Declaration files (`contexts/<id>.json`, the preset file, named Lorebooks) are described in the [card folder guide](card-folder.md#contexts-and-named-lorebooks).

Contexts need a provider that has turned them on. Until then, push refuses a card that declares them, and `sdk.capabilities().contexts` is `false`. Feature-detect it before every new call (`sdk.capabilities?.().contexts`, so an older SDK without the method does not throw); without it, each `sdk.context`, `sdk.batch` and `sdk.state.set` call, and each new `message.send` option, throws `NOT_SUPPORTED`. A new option is never sent as plain text on an older host. Only sandbox chat pages have `sdk.context`; classic pages do not. There is no tool-protocol server for this feature either: external agents use the CLI and the public skills.

## Check before you push

`hearthroom card push` calls the author-only preflight `POST /open/v1/role/context-preflight` (scope `role.write`) before it uploads anything. The server compiles every declared preset with the same compiler that will run it and returns, per context, the fixed-prefix size, the included materials and a provider-estimated credit range. Fixed material plus `maxOutputTokens` that does not fit `contextBudget` is an error; nothing is trimmed for you. The CLI shows the numbers as estimates and does not price anything itself. Workshop drafts use `POST /open/v1/workshop/context-preflight` through `hearthroom workshop update`.

An author's tool can check the platform switch before it writes anything: `POST /open/v1/role/context-preflight` with `{"fields":{"contexts":[]}}` answers `200` when contexts are on, and `400` with `message: "card_contexts_disabled"` when they are off. It needs a signed-in author with the `role.write` scope. No card is needed, and nothing is saved or charged. Inside a card, use `sdk.capabilities().contexts`.

## Run a context

```js
if (!sdk.capabilities?.().contexts) return showPlainFlow();

const result = await sdk.context.run('settle', {turn: 7}, {instance: 'north', label: 'North'});
if (result.settled && result.status === 'complete' && result.toolCall?.valid) applyMove(result.toolCall.args);
else if (result.settled && result.text && (result.status === 'complete' || result.reasonCode === 'output_limit')) showText(result.text);
```

Do not gate play with a pre-turn credit-cap confirmation dialog: let `run` execute directly and handle `INSUFFICIENT` or `MODEL_UNSUPPORTED` if refused. To recommend a default model or series for the card or a context, set `model.prefer` (1–5 `modelId` or series names from `hearthroom models --author`, never lane codes) in `card.json` or `contexts/<id>.json`. When the player overrides the card model in the host picker, contexts following the card default switch with it while explicit per-context `sdk.context.setModel` choices stay intact.

`run` resolves when the call ends. `status` is `complete`, `interrupted`, `stopped`, `failed`, `moderated` or `discarded`, and each is a normal resolution; only a refusal before any spending rejects. The result carries `callId`, `text`, `toolCall`, `reason` and `reasonCode` (the same tool shapes as card tools, when applicable), `charged`, `settled`, and optionally `inputTokens` and `cachedTokens` (non-negative integers included only when the server reports token usage; omitted otherwise). `settled: false` means the charge is not final yet. If the model lane is unavailable after admission, the terminal result, replay, and assistant entry carry `reason: 'service_unavailable'` and `toolCall: null`. Read `charged` and `settled` for the final cost. A reply of only spaces or line breaks counts as no text and ends `failed` (`interrupted` when the model only thought). When the model ends normally without writing any text or calling a tool, the settled result also carries `blankReply: {free, remaining, resetsAt}`: `free: true` means the blank reply itself was not charged (`charged` can still be above 0 when a recap ran before the call), and `remaining` is how many such replies are still free for the player that day when this one settled. `resetsAt` (ISO time) is when the count starts over; after it, show only whether this reply was charged. Each player gets a few free ones a day (days start at 04:00 UTC+8), shared between the main chat and context calls; later ones are charged as usual. A context call that ends with `reasonCode: "forced_tool_missing"` is already free, so it carries no `blankReply` and uses none of these. The field is absent for every other outcome, so treat a missing value as unknown and show nothing. A new attempt uses a new idempotency key.

For a main turn sent with `sdk.message.send`, the Promise resolves on acceptance. Read `message:done` for the terminal result. For a tool turn on an unavailable lane, `message:done` adds `reasonCode: "service_unavailable"` to the existing tool result. `sdk.context.run` reports the same condition in its terminal `reason`. See [Card tools](card-tools.md).

A context call ends and is billed the way a main turn on the same model is:

- A clean finish with thinking but no answer ends `interrupted`. A reply the output limit cuts off before any visible text is free.
- An empty reply to a call that forced a tool is free.
- A stop before any thinking or text appears is free. After that it bills the output written so far and the input, estimated from recent calls when the model has not reported it. A call that ends at its output limit bills any reported output above that limit at the limit. A failure whose usage report is cut short bills what streamed, by the platform's count.
- A call that produces nothing for 2 minutes, before its first content or between two pieces, is stopped.

When a context tool reply with partial prose reaches its output limit, the SDK returns `status: "interrupted"`, `toolCall: null`, `reason: "interrupted"`, and `reasonCode: "output_limit"` together. Replay and the assistant entry carry the same reason fields. If `text` contains a partial reply, the card can display it without applying a tool-driven state change. The script decides whether later steps can run with that text. The batch stays eligible for later calls within its remaining budget until it is closed or expires. Closing releases the unused reserve.

When a forced tool call ends without invoking the required tool, `sdk.context.run` resolves with `status: "failed"`, `toolCall: null`, `reason: "missing"` (no call, plain prose, or a different tool) or `"multiple_calls"` (multiple tool calls), `reasonCode: "forced_tool_missing"`, and `charged: 0`. Replay and the assistant entry carry the same reason fields so the card can branch on `reasonCode === "forced_tool_missing"` to retry or switch models.

One exception: when the context does not set `stream: true` and the whole reply is exactly the chosen tool's arguments as JSON, optionally in one code fence, it is taken as the tool call: `status: "complete"`, a valid `toolCall`, empty `text` and the normal charge. The tool's schema must have a required field and the reply may use only declared top-level fields. When the request carried several tools, only `{"name": <tool>, "arguments": {…}}` is taken.

| Option | Meaning |
| --- | --- |
| `instance` | Short key (`[A-Za-z0-9_-]`, 1–64). One declaration can have many instances, each with its own history and memory, up to 64 per declaration and 256 per conversation. Omitted is the default instance |
| `label` | Name shown on the instance chip (≤24 characters), set when the instance is created |
| `worldbooks` | Subset of the declared books for this instance, fixed at creation. A different list later is `CONFLICT` |
| `source` | Omit for the card; a DLC's `workshopId` from `sdk.workshop.list()` for a DLC |
| `tool` | One declared tool name. With a single declared tool it is chosen automatically |
| `messages` | Required for `assembly: "client"`, refused for platform assembly |
| `batch` | A `batchId` from `sdk.batch.open` |
| `idempotencyKey` | Same key and intent returns the same call and charges once. The SDK makes one if you omit it |
| `onDelta`, `signal` | Streaming text (declared `stream: true` only) and `AbortSignal` stop |

One call per instance runs at a time (`BUSY`); `main` and other instances run in parallel, up to a platform limit (default 16). `sdk.context.stop(callId)` stops one call, `list(id, opts)` reads that context's recorded entries (each with `status`, `charged` and `settled`; `interrupted` means the model wrote part of the reply and `charged` covers what it used (a reply cut off by a platform restart is free; summaries it had already finished are not), `failed` means no reply), `instances()` lists instances that already have records, `truncate(id, afterSeq, opts)` stops the instance and keeps history up to a sequence number, and `drop(id, opts)` stops it and deletes all its records so the next `run` starts empty. No call lists declarations, presets, Lorebooks or tools. Unknown ids, disabled sources and denied calls all return the same `CONTEXT_UNAVAILABLE`.

The page shows a bubble with the number of calls in progress. In a game with hidden roles its timing and number can give the story away. When `sdk.capabilities().runningBubble` is true, `sdk.context.showRunning(false)` hides it on this page and `showRunning(true)` brings it back; without the capability the call is `NOT_SUPPORTED`.

- A reload shows the bubble again, so declare it each time the card starts.
- Put a stop control of your own on screen (`stop(callId)` or the `signal` you passed to `run`). Keep it there for the whole secret phase: one that appears only during a call gives away the same thing.
- Players can always stop every call from the card activity records in the chat's More menu. Records and charges stay visible.
- The bubble still appears while the platform pauses the card for calling too often (`PAUSED`).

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

- `sdk.channel.append(events, {source?})` writes one event or up to 64 in order and returns `{seq}`. An event is `{kind, audience, text, speaker?, meta?}`: `kind` matches `[A-Za-z0-9_-]{1,48}`; `audience` is 1–16 tags (`[A-Za-z0-9_-]{1,64}`, such as `all`, `wolves`, `seat_3`) fixed when written; `text` is at most 2,048 bytes; `speaker` at most 64 characters; `meta` a plain object of at most 512 bytes that only the script reads.
- `select.audience` (1–16 tags) picks events sharing at least one tag; `select.kinds` (up to 32) narrows them by kind. `render` (required, at most 512 bytes) formats each event from `{{speaker}}`, `{{text}}` and `{{kind}}`, and must contain `{{text}}`. With `fold.marker`, an event of that kind removes the earlier events its audience covers, such as a dawn summary replacing the night's details.
- Each `run` adds the events written since that context's previous call, followed by `vars` (an empty `{}` is left out, unless there are no new events either, in which case the turn is `{}`). Earlier turns stay byte for byte the same, so the prefix cache keeps hitting.
- `sdk.channel.checkpoint({source?})` returns `{token}` for the current position; store it with the card's own save. Each stream keeps at most 16 checkpoints; a new one past that deletes the oldest, whose token then restores as `CONTEXT_UNAVAILABLE`, so the game continues from the save's own state without that stretch of seat memory. `sdk.channel.restore(token)` moves back to it and stops calls in flight (`BUSY` if one cannot be stopped in time; try again); `restore(null)` starts a new game; a token from another conversation is `CONTEXT_UNAVAILABLE`. Writing after a restore starts a new branch and leaves other checkpoints intact. `sdk.channel.unpin(token)` deletes a checkpoint you no longer need.
- Content is kept only while something still reaches it: the current position, a checkpoint, or a regenerate that can still be restored. Unpinning deletes only what that checkpoint alone reached; deleting the conversation deletes everything. Rewinding or regenerating `main` moves the stream back to before that turn; an event written while `main` is still replying belongs to that turn.
- `sdk.context.list` on a channel context lists only calls on the current timeline (after a restore or a new game, calls on another branch are not listed). A `user` entry's `content` is what the seat was sent (its new events, then `vars`); `vars` stays as the script passed it.
- Check `sdk.capabilities().channels` first; without it every `sdk.channel` call and `sdk.context.drop` throw `NOT_SUPPORTED`. Contexts with other history values are unaffected.

`assembly: "platform"` is the default: the platform assembles history and keeps the prefix cache stable for that context. `assembly: "client"` is for CLI-pushed cards that assemble their own prompt: every `run` carries `messages` (1–1,000 entries of role `user` or `assistant`, at most 1 MiB, the last a non-empty `user`). The platform still adds the preset, Lorebooks, tools and its safety text on the server (and the player's persona by default), but it does not compact; a request that does not fit is refused before spending. Cache hits then depend on your script only appending.

What the player's own settings add to `main` (response preferences, standing instructions, notebook, card values, custom system prompt) never enters a context; pass what it needs as `vars`.

By default a context also gets the player's persona. Set `"playerPersona": "omit"` in its declaration to leave the persona out and keep only the player's name; the platform's safety text stays either way. `include` or omitting the field keeps the default.

A context that only needs a quick, structured answer can set `"thinking": "off"`. On a model whose thinking can be turned off, the call runs without it, which is faster and leaves the whole `maxOutputTokens` for the reply. A model that decides on its own whether to think keeps doing so, and the platform adds room for that thinking on top of `maxOutputTokens`. A context with tools turns thinking off only on models where forced tool calls were measured with thinking off; elsewhere it keeps the default. `default` or omitting the field keeps the model's own setting.

Each context also gets a platform-owned voice guide in its cache-stable pre-history prefix (counted in preflight and quotes, never written into presets or pulled files). Set `"voice"` to `"dialogue"` (default when omitted, for natural spoken lines, table talk, quips, NPC replies, and judge verdicts without altering JSON or tool parameters), `"narrative"` (uses `main`'s default prose writing guide), or `"none"` (pure compute/JSON with zero voice tokens). Put `{{voiceSlot}}` in the context's preset to place the voice guide at a specific spot (preferably before `chatHistory` to preserve prefix caching; expands to an empty string for `"none"` or when `{{writingStyleSlot}}` is used); omit it to use the default pre-history slot. If the context's preset declares `{{writingStyleSlot}}`, the platform skips voice injection automatically.

A context's `input.schema` uses the same JSON Schema subset as card tools, with cost caps that preflight enforces: at most 1,024 regular-expression instructions in total, 32 non-string `enum`/`const` values, 1,024 string `enum` values, and schema nodes plus `required` keys within min(256, 768 ÷ `maxBytes` in KiB), which is 48 at 16 KiB and 12 at 64 KiB. Numbers in tool arguments and schemas are at most 64 characters, with exponents in float64 range.

`include` lets a context read visible dialogue text from `main` (`{"from":"main","turns":4}`) or from another context (`{"from":"id","instance":"key","entries":4}`). It never carries a preset, a Lorebook or a summary.

`"main": {"assembly": "client"}` in `card.json` applies the same idea to the chat itself. Register `sdk.main.onCompose(text => messages)`; the host asks it on every send. Regenerate reuses the frozen messages, Continue is not offered, and Agent and world modes are refused before spending. The platform guarantees prefix-cache stability only for platform assembly.

## Tools and models

A context may list only the card tools declared by the same source: the card's own, or a DLC's own tools. See [Card tools](card-tools.md) for declarations and schemas. Before choosing a tool, read `sdk.model.get().capabilities`; `tools` and `forcedTools` are `supported`, `unsupported` or `unknown`. Select a tool only when both are `supported`; otherwise run ordinary text. `unknown` means the platform has no measurement for the selected line and thinking setting. Treat it like `unsupported`: offer ordinary text, which still bills at the normal rate. The server never swaps model or supplier on its own.

A declaration's `model.family` restricts the context to one public model family. Without it the player's current model is used. When `sdk.capabilities().modelPicker` is true, `sdk.context.pickModel(id)` opens the player's own model picker for that context (the same picker as chat: groups, lines, reasoning depth and prices, limited to the lines the context may use); call it from a click, or it is `UNAUTHORIZED`. The platform saves the choice and resolves `{model, name, lane, thinkingDepth, thinkingDepthLabel}` (`thinkingDepthLabel` is the depth name in the player's language, as the picker shows it; depth values differ by model, so show the label rather than mapping values yourself), `model: null` when the player chooses the "same as chat model" row (the context's choice is cleared and it follows the chat model; picking a model from the list returns its id even when the chat uses it), or `null` when they cancel. Without the capability (older pages, `hearthroom preview`) it is `NOT_SUPPORTED`; fall back to your own list. A card can also draw its own list with `sdk.context.models(id)` and `sdk.context.setModel(id, modelId, {thinkingDepth?})`; `models` returns `{models, selected, selectedThinkingDepth, selectedThinkingDepthLabel}` and each model is `{id, name, lane?, family?, series?, vendor?}`: `name` and `lane` are the model and line label the player's picker shows, in the player's language; `family` is the value `model.family` takes; `series` is the picker group; `vendor` is the company that makes the model; a model that cannot do the context's tool is `MODEL_UNSUPPORTED`. A reasoning depth chosen with the model replaces the declaration's `thinking` for that context; `""` or omitted leaves the declaration in charge, and `setModel(id, '')` clears both.

## Cost, quotes and batches

`sdk.context.quote(id, vars, opts)` and `quoteMany([{id, vars, ...}])` (1–16 items, same order back, each `{ok, quote}` or `{ok:false, code}`) return whole credits without creating an instance or calling a model:

| Field | Meaning |
| --- | --- |
| `expectedCharge` | Estimated reply charge in whole credits using the projected input and configured output budget at uncached rates. Use it to display “Estimated cost: N credits” |
| `maxCharge` | Admission estimate, `requestMaxCharge` + `compactionMaxCharge`. Use it for batch funding |
| `generatedAt`, `expiresAt` | A quote lasts at least 60 seconds. Admission recalculates the estimate |
| `warnings` | Settings that will not apply as asked, each `{code, field, requested, applied, reason}`. `thinking_depth_unsupported` means the saved thinking depth is not offered by this model and the call runs at the model's default |

`compactionMaxCharge` is zero when the projected history and request leave no paid compaction to reserve. If paid compaction is possible, its allowance is part of `maxCharge`. Local assembly quotes without messages use the declared context budget for the displayed estimate. The final charge follows actual usage, including any compaction that ran. `run` re-estimates before spending and returns `CHARGE_LIMIT` if the estimate exceeds the declaration's `maxChargePerCall`. The platform does not force a confirmation. Draw your own dialog from the quote, ask once for several calls, or call without asking; the page, not the script, reads the click gesture.

Prices are the main chat's for the same model and time. Where a model has an off-peak price, the quote and the call use the price of the moment the call is admitted, and the call keeps it until it settles. Lorebook entries a context recalls share one allowance, the same as a main turn's, measured against the context budget.

For several calls under one approval, add their `maxCharge` values to fund the batch. Each quote prices one context; a card with several contexts adds them up itself.

```js
const batch = await sdk.batch.open({maxCharge: 120});
await Promise.all([
  sdk.context.run('diplomat', {a: 1}, {batch: batch.batchId}),
  sdk.context.run('advisor', {a: 1}, {batch: batch.batchId}),
]);
const done = await sdk.batch.close(batch.batchId);  // {status: 'closing'|'closed', charged, settled}
```

Calls draw from the batch reserve. When a context call settles, its unused reserve becomes available for later calls in the same open batch. A main turn sent with `message.send(text, {batch})` also returns its unused reserve to the batch. Any unused reserve from its separate background memory job returns to the wallet. A shortfall is `INSUFFICIENT` before spending. `closing` means a call is still settling and `charged` is the running total. Close again later for the final value. A call on a closed or expired batch is `BATCH_CLOSED`.

Two limits apply. Per account, quotes, `quoteMany` and `batch.open` share one request limit (60 per minute by default). Over it the server answers 429 with `Retry-After`, which the SDK reports as `RATE_LIMITED`. `quoteMany` counts one request per item (1–16) and is refused whole when the allowance is short; `batch.close` is not limited. Separately the server watches call frequency: an unusual, sustained rate is recorded and then pauses only the conversation that triggered it (`PAUSED`, with a retry delay). Normal play, including background calls from your script, is not capped by credit amount.

## Pacing your calls

Every `sdk.context`, `sdk.channel` and `sdk.state` call shares the player's connection to the platform. When a card sends many at once, some wait their turn and still succeed. When it keeps sending far more than play needs, a call is refused with `RATE_LIMITED` and a delay in `err.data.retryAfter`. A refused call did nothing.

- Wait the delay, then send the call again. Do not retry in a tight loop.
- Resend `run` with the same `idempotencyKey`. If the first one was accepted, you get its answer back and pay once. A new key starts a new, separately charged call.
- Before you resend a write, check that a newer one has not already gone through.
- Read what changed, not everything. Keep the last `seq` you have and pass it as `afterSeq`; read again when a call ends or the player acts, not on a timer.
- Ask for `models` once and reuse the answer for every seat with the same settings.

## Getting a result into `main`

Nothing is written back automatically. Choose what your script does:

- `sdk.message.send(text, {as: 'card', from: {context: 'north'}})` sends a player-role message that the page labels as sent by the card, with "@" and the context's name when `from` names one. The model sees an ordinary player message.
- `sdk.state.set({money: 73})` writes card values (existing paths only, 16 KiB at most, `BUSY` while `main` is generating). It calls no model.
- Pass the result as `vars` to another context.

Showing a context's output as an AI message in `main` is not available.

## Hidden contexts and what stays private

`visible: false` hides the tab's contents and its export from the player. Call counts and credits still show. This is not secrecy: your script reads the recorded outputs and so can anyone with browser developer tools. Nothing on the page can list a declaration, preset, Lorebook name or entry, but any output a player sees can be copied, and prompt injection can try to draw private material out of any model. Keep high-value private material out of any context with `playerLore: "allow"`.

## Workshop

An author's DLC may declare contexts bound to its own Lorebook entries and its own tools; a player extension may not. A DLC context runs only while that DLC is enabled in the conversation. Pass `source: workshopId` for it.

## Errors

| Code | Cause |
| --- | --- |
| `NOT_SUPPORTED` | The host or platform has no contexts |
| `INVALID_ARGS` | Bad arguments, or `messages` mismatched with the assembly |
| `CONTEXT_UNAVAILABLE` | Unknown, disabled or denied context |
| `CONFLICT` | Same idempotency key with another intent, or changed instance books or label |
| `BUSY` | Instance already running, concurrency limit, or `main` generating for `state.set` |
| `LIMIT_REACHED` | Instance count limit, or fixed material and the latest turn do not fit the context budget |
| `INSUFFICIENT` | Credits or batch budget too low |
| `CHARGE_LIMIT` | Estimate above `maxChargePerCall` |
| `PAUSED`, `RATE_LIMITED` | Frequency pause, or too many calls or quotes at once; wait the retry delay |
| `MODEL_UNSUPPORTED` | Selected model cannot do the context's tool |
| `BATCH_CLOSED` | Batch closed, expired or unknown |
| `NETWORK` | Anything else |
