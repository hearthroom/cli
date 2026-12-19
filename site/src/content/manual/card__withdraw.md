---
slug: "card/withdraw"
command: "hearthroom card withdraw"
short: "Withdraw a pending review submission for a card you own"
parent: "card"
---

# hearthroom card withdraw

Withdraws the current pending review submission for a card you own.
Pass a community card number, a provider role ID, a linked owned card folder
(current directory by default), or --role <id>.

Only a pending author submission can be withdrawn. Withdrawing removes it from
the reviewer queue while leaving any approved public version and the card's
current visibility unchanged. Already decided (approved or rejected)
submissions cannot be withdrawn.

## Usage

```
hearthroom card withdraw [card-id-or-dir] [flags]
```

## Options

```
      --role string   owned provider role ID or community card number (instead of a folder)
```

## Global options

```
      --api string          provider API base (default from config or https://api.arkolink.com)
      --config-dir string   config directory (default $HEARTHROOM_CONFIG_DIR or the user config dir)
      --json                machine-readable JSON output
      --site string         community site (default from config or https://sukisuki.ai)
```

## See also

- [`hearthroom card`](/manual/card/) — Work with card folders: init, check, push, validate, render, preview, pull, import, list, rate, submit, withdraw
