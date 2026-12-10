---
title: Hearthroom CLI
---

# Hearthroom CLI

`hearthroom` is the command-line client for [Hearthroom](https://sukisuki.ai), the open community for AI character cards. It is built for AI coding agents that have a shell and for the authors who run them.

## Official domains

These exact hosts belong to the same Hearthroom community and its connected services; a different host is not automatically official.

- `sukisuki.ai` is the primary community site. `hearthroom.club`, `sukisuki.chat`, and `sukisuki.pro` serve the same community directly, without redirecting to the primary site; each `www` redirects to its own root. Sign-in sessions are separate by origin.
- `play.sukisuki.ai`, `play.hearthroom.club`, `play.sukisuki.chat`, and `play.sukisuki.pro` host card apps; they do not redirect to the primary site.
- `cli.hearthroom.club`, `cli.sukisuki.ai`, `cli.sukisuki.chat`, and `cli.sukisuki.pro` serve the CLI documentation directly; they do not redirect to the primary community site.
- The `downloads` subdomain of each of the four community roots serves app downloads; `playground` serves the playground; `c<card-id>` hosts an isolated card sandbox. These hosts do not redirect to the primary site. Sandbox content is authored by card creators.
- `api.arkolink.com` serves the Arkolink API and `console.arkolink.com` handles accounts and billing. If you already use Hearthroom CLI, upgrade to the latest release and run `hearthroom auth status` to renew your saved sign-in. If the CLI asks you to sign in again, run `hearthroom auth login`.



## What it does

- A card is a folder of plain files: Markdown for the definition and openings, `card.json` for short fields, `lorebook.json`, `rules.json`, and `assets/` for media. Format: /guides/card-folder/
- `hearthroom card push` syncs the folder to a private trial card on the connected provider; `--create` makes a card that stays. Details: /guides/trial-cards/
- `hearthroom card validate` returns the provider's pre-publish report with the character limits it enforces.
- `hearthroom card render` shows an opening after your display rules, with the same engine the play page uses, and how each rule fared.
- `hearthroom card import` converts SillyTavern PNG / JSON / CHARX cards and MMD three-file sets and lists every field it could not place.
- `hearthroom play -m "…" --allow-spend` sends a message and streams the reply; `hearthroom play --continue --allow-spend` resumes the latest eligible saved Agent preparation. Both may spend credits and require `--allow-spend`. Continue charges only new model usage; earlier charges stay unchanged, and continuation may still incur charges if it fails.
- Also: `card pull`, `card list`, `search`, `tags`, `author`, `media upload|ls|rm|models|generate`, `models`, `wallet`, `whoami`, `upgrade`.
- Every command accepts `--json`. `hearthroom auth login` signs in with a one-time code you approve on any device, so it works over SSH; agents use `--no-wait` then `--resume`. `HEARTHROOM_TOKEN` skips sign-in.

## Install

macOS (Homebrew):

```sh
brew install hearthroom/tap/hearthroom
```

macOS and Linux (shell script):

```sh
curl -fsSL https://raw.githubusercontent.com/hearthroom/cli/main/install.sh | sh
```

Windows (Scoop, or the PowerShell script):

```powershell
scoop bucket add hearthroom https://github.com/hearthroom/scoop-bucket; scoop install hearthroom
irm https://raw.githubusercontent.com/hearthroom/cli/main/install.ps1 | iex
```

More: /guides/install/ · builds for every platform: https://github.com/hearthroom/cli/releases

## A typical loop

```sh
hearthroom auth login
hearthroom card import mira.png --language en  # → folder "Mira", with a report of unmapped fields
hearthroom card push Mira --validate --json
hearthroom play Mira -m "Is the light on tonight?" --allow-spend --json
hearthroom card push Mira --create         # keep it
```

## For agents

Read /llms-full.txt for the complete manual and guides in one file, or any page here as Markdown by appending `.md` to its path (for example /manual/card/push.md). Output shapes are stable per command; errors are one JSON object with a non-zero exit code. Guide: /guides/agents/. The writing craft is a separate skill set, https://github.com/hearthroom/skills; `card init` and `card import` leave an AGENTS.md in the folder that points to it.

## Links

- Manual: /manual/
- Guides: /guides/install/ · /guides/card-folder/ · /guides/trial-cards/ · /guides/agents/
- Source and releases: https://github.com/hearthroom/cli
- Community: https://sukisuki.ai · https://discord.gg/sukisuki
