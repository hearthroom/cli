---
slug: "game/preview"
command: "hearthroom game preview"
short: "Preview a full-page game card locally with a synthetic SDK, screenshots and console errors"
parent: "game"
---

# hearthroom game preview

Serves a full-page game card locally with a built-in synthetic Hearthroom SDK
(zero credits, offline, no push required), capturing phone (390x844) and desktop
(1440x900) screenshots plus console, uncaught exception and asset-request errors.

By default this command starts a temporary local server, drives headless Chrome
across the configured viewports, writes PNG screenshots and report.json under
<dir>/preview/game-shots/ (never uploaded by card push), prints the screenshot
paths and error list, and exits 1 if any console, exception or asset errors occurred.

Pass --serve to keep the local server running and print an interactive URL you
(or a browser-equipped agent) can open directly. All AI calls (sdk.context.run,
sdk.context.quote*, sdk.batch.*, sdk.message.send) return local mock responses
synthesized from card.json tools (or loaded from --replies / preview/game-replies.json).

The synthetic SDK faithfully simulates the platform behaviors in sandbox-contract.json:
- archive.save/open/start/fork close the stage, emit stage:close then conversation:switch,
  and emit a revision-less reset followed by a revision-bearing reset on history.onChange
- concurrent archive writes reject immediately with BUSY and still count toward 10/min
- history.capabilities() starts unavailable (no_conversation) on load until initial reset
- sdk.channel keeps the shared event stream, and sdk.context.list shows what each seat
  reading it was sent

## Usage

```
hearthroom game preview [dir] [flags]
```

## Examples

```
hearthroom game preview ./my-game
  hearthroom game preview ./my-game --sizes 390x844 --theme both
  hearthroom game preview ./my-game --serve --open
  hearthroom game preview ./my-game --json
```

## Options

```
      --check              capture headless Chrome screenshots and console errors, then exit (default)
      --lang string        player locale for sdk.user.get().locale (default from card.json or zh-Hant)
      --mode string        synthetic SDK mode: normal, no-contexts, paused-open, insufficient, limited-quote, limited-run (default "normal")
      --open               open the local preview URL in the default browser (implies --serve)
      --out string         directory for screenshots and report.json (default <dir>/preview/game-shots)
      --port int           local TCP port (0 picks a free port)
      --replies string     JSON file mapping context/tool names to local mock AI replies
      --serve              keep the local synthetic preview server running and print its URL
      --sizes string       viewports as WxH,WxH (default 390x844,1440x900)
      --theme string       theme to preview: dark, light or both (default "dark")
      --timeout duration   per-viewport timeout (default 45s)
      --wait duration      extra settle delay after mount before taking each screenshot (default 1.2s)
```

## Global options

```
      --api string          provider API base (default from config or https://api.arkolink.com)
      --config-dir string   config directory (default $HEARTHROOM_CONFIG_DIR or the user config dir)
      --json                machine-readable JSON output
      --site string         community site (default from config or https://sukisuki.ai)
```

## See also

- [`hearthroom game`](/manual/game/) — Create, check, test and preview Hearthroom game cards
