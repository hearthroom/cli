# Testing

## Unit tests

```sh
go test ./...
```

Fixtures are built in the tests themselves (PNG chunks, CHARX archives, MMD
files, a fake OAuth provider, a fake WebSocket stream), so the suite runs
offline on Linux, macOS and Windows.

Workshop command regressions exercise create → list → get → full-draft update
→ publish → unpublish against HTTP fixtures. They check bearer authentication,
revision and intent tokens, derived metadata stripping, unsafe file rejection
before writes, policy revision zero, and Provider denial propagation. These
fixtures verify client requests, not durable Provider saves or public projection.
See [Workshop extensions](workshop.md) for the user workflow.

## Sandbox SDK contract

Download the [public sandbox contract](https://github.com/hearthroom/hearthroom/blob/main/web/public/contracts/sandbox-contract.json)
and compare it with the copy embedded in the CLI:

```sh
HEARTHROOM_SANDBOX_CONTRACT=/path/to/sandbox-contract.json \
  go test ./internal/check -run TestSandboxSDKContract -v
```

CI downloads the public contract and checks SDK keys, capabilities, share
properties and event names. If it reports drift, copy the public file to
`internal/check/sandbox-contract.json` unchanged, then refresh the text that
`hearthroom docs stage` prints:

```sh
scripts/sync-stage-docs.sh
```

An ordinary test compares the two: a function or event in the contract without
an entry in `internal/stagedocs/docs` fails. Never edit either copy by hand.

CI reads the contract from the website's main branch, so `main` here also fails
when the website changes the contract. Whoever changes it tells the CLI in the
same release.

## End-to-end tests

`internal/e2e` runs the CLI's own code paths against a real provider. It is
skipped unless two variables are set:

| Variable | Meaning |
|---|---|
| `HEARTHROOM_E2E_API` | Provider API base, e.g. `http://localhost:8890` |
| `HEARTHROOM_E2E_SESSION` | Full `Cookie` header value (cookie name and value) for a signed-in test account |
| `HEARTHROOM_E2E_SPEND=1` | Also run the paid turn in the play test (charges the test account) |

The session cookie is used only to approve the CLI's OAuth request headlessly,
the way a browser would; login, push, pull, validate, media and play then go
through the CLI packages. Use a disposable account on a local or staging
provider. Do not point the suite at a production account.

```sh
HEARTHROOM_E2E_API=http://localhost:8890 \
HEARTHROOM_E2E_SESSION='session_name=session_value' \
go test ./internal/e2e/ -v -count=1
```

What the suite covers:

- login → `/me`, client registration reuse, logout and revocation;
- trial push with two assets (uploaded once, references rewritten), server
  validation, a no-op second push, a welcome-only third push, pull with
  media download and a file-level comparison;
- owned card create, Lorebook entry update and delete, display rule update,
  cleanup;
- conversation start and resume, history, the spend gate, and (with
  `HEARTHROOM_E2E_SPEND=1`) one streamed turn whose events arrive in order
  and whose reply lands in history.

### Local provider notes

A provider's conversation surface is usually enabled only when a model relay
is configured, and relay URLs must be HTTPS. For local runs the CLI was
verified against a provider whose relay pointed at a small fake
OpenAI-compatible server over TLS with a self-signed certificate trusted by the
provider process. The fake relay streams a fixed reply, so the paid turn
exercises the full path (ticket, handshake, frames, settlement) without an
upstream model.

The WebSocket route accepts `protocolVersion=2`; the CLI sends that.

## Lorebook data preservation

Push regressions cover enabled and disabled entries through owned and trial
payloads, repeated pushes, removal before grouped entries, explicit `--prune`,
external entries, blank content, and interrupted batches from an older CLI.
Assertions check counts, stable entry identities, enabled state, matching options
and author group settings. Provider acceptance additionally reads the persisted
PostgreSQL rows; an HTTP fixture alone does not prove the receiving service saves
all entries.

## Local multiplayer preview

`go test ./internal/preview` verifies the embedded local room simulator, route
serving, single-player isolation, and (when `node` is on `PATH`) the
`multiplayer_preview_test.mjs` hub and bridge suite covering multi-player
seating, spectator joins, tab disconnect/reconnect, hidden data isolation,
mock room AI states/failure/pause, text refusal simulation, and room end.

## Push preflight source contract

The regular suite covers exact rewritten UTF-8 rule sizes, zero card writes on
preflight or author-asset rejection, partial progress and dry-run state isolation.
To also compare limits with the receiving Provider source, run:

```sh
HEARTHROOM_PROVIDER_SOURCE=/path/to/server/provider \
  go test ./internal/sync -run TestProviderPreflightContract -v
```

This source check requires no server process or database. Without the variable,
that additional cross-repository check is explicitly skipped; HTTP fixtures do
not prove a deployed Provider's behavior.

## Replacing a folder with pull

Pull regressions exercise existing optional content becoming absent and two
alternate openings becoming one or none, then run Load → Push to verify that
old Lorebook entries, rules and openings are not published to the next target.
Failed optional reads retain warnings and must not authorize removing the
unknown section's files. Cleanup preserves notes, assets, non-Markdown files
and nested directories, and refuses to traverse a linked openings directory.

For a receiving-service check, use a dedicated local Provider and account:
push a full source to trial and owned targets, pull a minimal card over that
source, push again, and read every target back into fresh folders. Keep these
persistent readbacks distinct from HTTP-fixture unit-test results.


## Card tool validator agreement

`internal/cardtools/tools.go` is the same bounded validator as the receiving Provider. Check source agreement without network or database access:

```sh
HEARTHROOM_PROVIDER_SOURCE=/path/to/server/provider go test ./internal/cardtools -run TestProviderCardToolsContract
```

Without the variable the cross-repository assertion is explicitly skipped. The regular suite still verifies manifest declaration/clear/pull, invalid schema rejection, selected-tool paid frames, legacy Provider rejection and terminal result DTOs. These are local fixture proofs; real model capabilities and a deployed SDK require their own measured readback.

## Card tool validator source

`internal/cardtools/tools.go` is copied in full from the Provider's
`internal/service/cardtools/tools.go`. When the rules change, copy the file from
the reviewed Provider revision and then compare the source and run the tests.

```sh
HEARTHROOM_PROVIDER_SOURCE=/path/to/provider \
  go test ./internal/cardtools -run TestProviderCardToolsContract -v
```

Provider CI compares its rules with the committed CLI copy. The CLI's offline
tests exercise the bundled validator without needing a Provider checkout.
