---
slug: "card"
command: "hearthroom card"
short: "Work with card folders: init, check, push, validate, render, preview, pull, import, list, rate, submit, withdraw"
parent: "hearthroom"
---

# hearthroom card

Work with card folders. A card is a folder of plain files (see
https://cli.hearthroom.club/guides/card-folder/). init and import write an
AGENTS.md into the folder so a coding agent knows the loop and where the
card-writing skills are: https://github.com/hearthroom/skills.

## Commands

- [`hearthroom card check`](/manual/card/check/) — Local checks of the folder before a push: rules, markers, sandbox API use, protocol health
- [`hearthroom card import`](/manual/card/import/) — Convert a SillyTavern PNG/JSON/CHARX card, an AI Fengyue or RiliAI export, or an MMD file set into a card folder
- [`hearthroom card init`](/manual/card/init/) — Create a new card folder
- [`hearthroom card list`](/manual/card/list/) — List your cards on the provider
- [`hearthroom card preview`](/manual/card/preview/) — Open the folder in the real sandbox chat shell with a fake host, offline
- [`hearthroom card pull`](/manual/card/pull/) — Write one of your cards to a folder
- [`hearthroom card push`](/manual/card/push/) — Sync the folder to the provider (a private trial card by default)
- [`hearthroom card rate`](/manual/card/rate/) — Answer the content-rating questionnaire and write rating.json
- [`hearthroom card render`](/manual/card/render/) — Show an opening after the card's display rules, as the player's renderer receives it
- [`hearthroom card revert`](/manual/card/revert/) — Revert a card's draft to its published version
- [`hearthroom card review-status`](/manual/card/review-status/) — Read your card's published version and latest review submission
- [`hearthroom card state`](/manual/card/state/) — Show or manage the shared state players write on the linked card
- [`hearthroom card status`](/manual/card/status/) — Show what a folder is linked to and which sections changed
- [`hearthroom card submit`](/manual/card/submit/) — Submit the linked card for review on the community site, with its content rating
- [`hearthroom card validate`](/manual/card/validate/) — Show the provider's pre-publish validation for the pushed card
- [`hearthroom card view`](/manual/card/view/) — Show a community card
- [`hearthroom card visibility`](/manual/card/visibility/) — Read or change who can access the linked card
- [`hearthroom card withdraw`](/manual/card/withdraw/) — Withdraw a pending review submission for a card you own

## Global options

```
      --api string          provider API base (default from config or https://api.arkolink.com)
      --config-dir string   config directory (default $HEARTHROOM_CONFIG_DIR or the user config dir)
      --json                machine-readable JSON output
      --site string         community site (default from config or https://sukisuki.ai)
```

## See also

- [`hearthroom`](/manual/hearthroom/) — Write, push, validate and import character cards for Hearthroom
