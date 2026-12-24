---
title: Component sources
---

# Component sources

A source is a public GitHub repository of game components. The [Components page](https://sukisuki.ai/components) lists them by source, and `hearthroom component` installs from them.

| Source | Scope & maintenance | Who sees it |
| --- | --- | --- |
| Official (`official/*`) | 5 stable core components (`game-core`, `engine-phaser`, `engine-three`, `engine-godot`, `multi-context-table`), manually promoted from verified community releases by the Hearthroom team | Everyone, in the catalog by default |
| Community (`community/*`) | Primary iteration source for all components (UI kits, input, AI helpers, templates, audio/FX, plus active iteration of the 5 core components on the same SemVer line); reviewed by community maintainers and auto-indexed on merge | Everyone, in the catalog by default |
| Other | Any component maintained by the repository's owner | Accounts that have added it |

Each source sets its own rules for what it accepts, in its README and contribution notes. The catalog shows which source each component comes from.

## Adding a source

Open the [Components page](https://sukisuki.ai/components) and choose Add source, then enter the repository as `owner/repo` or its GitHub address. A source can also share a link to its page on the site; open it and choose Add this source. From the command line:

```sh
hearthroom component source add github:owner/repo
hearthroom component source ls
hearthroom component source rm github:owner/repo
```

`source add` also accepts the link to the source's page. The list is saved to your account, so a source added on the website is available to the CLI right away and the other way round. An account can add up to 20 sources. A source's name must not be `official`, `community` or `gh` and must differ from the names already in your list. Removing a source does not touch component files already in your cards.

After you sign in, you can open the page of a source you have not added and browse its components. Installing from it needs the source in your list.

<a id="create"></a>

## Creating a source

1. Create a public GitHub repository with a `hearthroom-source.json` at its root:

   ```json
   {
     "protocol": 1,
     "name": "my-parts",
     "title": { "zh-Hant": "我的組件", "en": "My components" },
     "owner": "your-author-name",
     "contact": "https://github.com/owner/repo/issues",
     "license": "MIT",
     "components": ["components/door"]
   }
   ```

   `name` is the source's short name, 2–32 lowercase letters, digits or hyphens. `license` is the SPDX ID that applies when a component does not name its own. `components` lists each component folder, up to 200.

2. Give each component folder a `component.json`. Its `id` is `<source name>/<component name>`, with a semantic `version`, a `kind` (`core`, `engine-adapter`, `ui`, `library`, `template` or `asset-pack`; `library` is for code that card scripts call and that has no screen of its own), an `engine` (`phaser`, `three`, `godot`, `dom` or `none`), `title` and `summary` in at least `zh-Hant` and `en`, a `rating`, the `entry` file, the `requires` and `provides` lists and an `agentGuide` file for AI agents. The [component schema](https://github.com/hearthroom/components/blob/main/contracts/schemas/component.schema.json) has every field, including the required `authors`, `cover` and `saveVersion`.

3. Write a `README.md` at the root for the source page and one in each component folder for its component page. `README.zh-Hant.md`, `README.zh-Hans.md`, `README.en.md`, `README.ja.md` and `README.ko.md` are shown to visitors in that language, with `README.md` as the fallback. Each file can be up to 64 KiB. The site shows Markdown only, treats embedded HTML as text, and turns relative links and images into GitHub addresses at the same commit. Say in the root README what the source accepts and how to contribute.

4. Run `hearthroom component pack` at the repository root. It writes the size and SHA-256 of every file into `files` of each `component.json`, generates the source index `hearthroom-index.json`, and prints the link to the source's page on the site, for example `https://sukisuki.ai/components/sources/gh/owner/repo`. Commit the updated `component.json` files and the index.

5. Tag each release `<component name>@<version>`, for example `door@1.0.0`. Installs resolve the tag, not the default branch; a version listed in the index without its tag cannot be installed yet.

6. Share the source page link or the `component source add` command.

`hearthroom component pack --check` checks the files and index without writing them, which suits a CI job. For a source you run yourself, the site reads the index on the default branch and refreshes it about every 10 minutes.

A component in your source can depend on components in the same repository and on components published in the official or community source. A dependency on another person's source is not installed automatically; the card's author adds it with `component add`.

<a id="submit"></a>

## Submitting to the community or official source

Submit new components and day-to-day iterations to the **community source** (`hearthroom/components-community`). Read its [AI submission guide (`AGENTS.md`)](https://github.com/hearthroom/components-community/blob/main/AGENTS.md) and [contribution guide (`CONTRIBUTING.md`)](https://github.com/hearthroom/components-community/blob/main/CONTRIBUTING.md) before you start. The **official source** (`hearthroom/components`) keeps only stable releases of the 5 core components, manually promoted from verified community tags.

| | Official source (`official/*`) | Community source (`community/*`) |
| --- | --- | --- |
| Repository | [hearthroom/components](https://github.com/hearthroom/components) | [hearthroom/components-community](https://github.com/hearthroom/components-community) |
| Scope | Stable releases of the 5 core components (`game-core`, `engine-phaser`, `engine-three`, `engine-godot`, `multi-context-table`) | All components and active iteration (including the 5 core components on the same SemVer line) |
| License | MIT; bundled assets list their own licenses | MIT, Apache-2.0, BSD-2-Clause or BSD-3-Clause |
| Review & publish | Team manually promotes verified core tags from community | Community maintainers review and approve PRs; merge triggers automatic `<name>@<version>` tagging and catalog indexing |
| Maintenance | The Hearthroom team | Component authors and community maintainers |

1. Fork [hearthroom/components-community](https://github.com/hearthroom/components-community), add your component folder under `components/` and list it in `hearthroom-source.json`.
2. From the repository root, run `hearthroom component submit --to community components/<name>`. It runs the same checks as the repository's CI and prints the next steps and the address to open the pull request.
3. Commit the updated `component.json` and `hearthroom-index.json` and open the pull request.

Once CI passes and a community maintainer approves and merges the pull request, the workflow automatically tags `<name>@<version>` and publishes the component to the catalog. Every new version is a new pull request; a version number cannot be reused for different content. When a version is withdrawn, cards that already include its files keep them.
