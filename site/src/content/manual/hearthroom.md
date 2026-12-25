---
slug: "hearthroom"
command: "hearthroom"
short: "Write, push, validate and import character cards for Hearthroom"
---

# hearthroom

hearthroom is the command-line client for Hearthroom.

Cards live in folders you can version and hand to an AI agent. Push a folder to
a private trial card on the connected provider, validate it, play it, pull it
back, or import cards from SillyTavern and MMD. Every command accepts --json.

Agents: start at https://sukisuki.ai/llms.txt for the card model, what needs
sign-in or spends credits, and the Markdown sources of the guide and API reference.
For a card with rules, styles or scripts, read `hearthroom docs stage`: every function,
event, error and limit of the chat page, offline.
To write a good card, not just move one, install the card-writing skills:
https://github.com/hearthroom/skills (card init and card import also leave an
AGENTS.md in the folder that says so).

## Commands

- [`hearthroom auth`](/manual/auth/) — Sign in to the connected card provider
- [`hearthroom author`](/manual/author/) — Show a community author
- [`hearthroom card`](/manual/card/) — Work with card folders: init, check, push, validate, render, preview, pull, import, list, rate, submit, withdraw
- [`hearthroom completion`](/manual/completion/) — Shell completion: install, uninstall, or print the script
- [`hearthroom component`](/manual/component/) — Manage Hearthroom components and sources
- [`hearthroom docs`](/manual/docs/) — Read the reference documentation offline
- [`hearthroom game`](/manual/game/) — Create, check, test and preview Hearthroom game cards
- [`hearthroom lorebook`](/manual/lorebook/) — Build or check lorebook.json, or read and edit individual Lorebook entries
- [`hearthroom media`](/manual/media/) — Manage your media library, upload card images and generate images
- [`hearthroom models`](/manual/models/) — List models the provider offers
- [`hearthroom play`](/manual/play/) — Talk to a card from the terminal (experimental)
- [`hearthroom preset`](/manual/preset/) — Check and manage your prompt presets
- [`hearthroom review`](/manual/review/) — Staff tools for card review (the server decides who may use them)
- [`hearthroom search`](/manual/search/) — Browse or search the community board (no sign-in needed)
- [`hearthroom tags`](/manual/tags/) — List community tags or platform preset category tags
- [`hearthroom upgrade`](/manual/upgrade/) — Update hearthroom to the latest release
- [`hearthroom version`](/manual/version/) — Print the version
- [`hearthroom wallet`](/manual/wallet/) — Show your credit balance and plans
- [`hearthroom whoami`](/manual/whoami/) — Show the signed-in account on the provider and the community site
- [`hearthroom workshop`](/manual/workshop/) — Create and edit workshop extensions, or publish your own author DLC

## Options

```
      --api string          provider API base (default from config or https://api.arkolink.com)
      --config-dir string   config directory (default $HEARTHROOM_CONFIG_DIR or the user config dir)
      --json                machine-readable JSON output
      --site string         community site (default from config or https://sukisuki.ai)
```

