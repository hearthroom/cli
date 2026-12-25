---
slug: "docs/stage"
command: "hearthroom docs stage"
short: "Read the Stage API: what a card's rules, styles and scripts can use on the chat page"
parent: "docs"
---

# hearthroom docs stage

Print the Stage API as Markdown. It describes every sdk function and event with
its parameters, errors, limits and an example, the parts of the page with
guaranteed names, and what display rules and card styles can do.

Without an argument the command lists the topics. The text belongs to this
version of the command line tool and needs no network. The current text is at
https://sukisuki.ai/en/developers/stage.

## Usage

```
hearthroom docs stage [topic | function | event] [flags]
```

## Examples

```
hearthroom docs stage
  hearthroom docs stage saves
  hearthroom docs stage sdk.save.set
  hearthroom docs stage message:done
  hearthroom docs stage --all > stage-api.md
```

## Options

```
      --all   print all topics in one text
```

## Global options

```
      --api string          provider API base (default from config or https://api.arkolink.com)
      --config-dir string   config directory (default $HEARTHROOM_CONFIG_DIR or the user config dir)
      --json                machine-readable JSON output
      --site string         community site (default from config or https://sukisuki.ai)
```

## See also

- [`hearthroom docs`](/manual/docs/) — Read the reference documentation offline
