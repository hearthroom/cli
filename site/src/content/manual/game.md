---
slug: "game"
command: "hearthroom game"
short: "Create, check, test and preview Hearthroom game cards"
parent: "hearthroom"
---

# hearthroom game

Create, check, test and preview Hearthroom game cards

## Commands

- [`hearthroom game check`](/manual/game/check/) — Check a game's declaration, installed component files and promotion images
- [`hearthroom game compare`](/manual/game/compare/) — Find the first difference between two local traces without running a card
- [`hearthroom game init`](/manual/game/init/) — Create a playable starter game card with pinned components and game tags
- [`hearthroom game preview`](/manual/game/preview/) — Preview a full-page game card locally with a synthetic SDK, screenshots and console errors
- [`hearthroom game test`](/manual/game/test/) — Replay commands and recorded tool calls in Node.js and print the state hash

## Global options

```
      --api string          provider API base (default from config or https://api.arkolink.com)
      --config-dir string   config directory (default $HEARTHROOM_CONFIG_DIR or the user config dir)
      --json                machine-readable JSON output
      --site string         community site (default from config or https://sukisuki.ai)
```

## See also

- [`hearthroom`](/manual/hearthroom/) — Write, push, validate and import character cards for Hearthroom
