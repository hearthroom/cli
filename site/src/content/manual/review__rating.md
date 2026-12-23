---
slug: "review/rating"
command: "hearthroom review rating"
short: "Correct a card's content rating (for reviewers)"
parent: "review"
---

# hearthroom review rating

For reviewers. Corrects a card's content rating: G, P, PG12, PG15 or R.

Without --yes this only shows the card's name, its rating now and the new one;
"allowed" is false when your account cannot change this card. Check them, then
run the same command again with --yes. The new rating also becomes the lowest
one the author can submit for this card. The author of a published card is
notified and reads your --reason. The site records the change and decides
whether your account may make it.

## Usage

```
hearthroom review rating <cardNumber> --set <rating> --reason <text> [flags]
```

## Options

```
      --operation-id string   stable UUID to reuse when retrying this request
      --reason string         why the rating is wrong; the author of a published card reads it
      --set string            new rating: G, P, PG12, PG15, R
      --yes                   change the rating now
```

## Global options

```
      --api string          provider API base (default from config or https://api.arkolink.com)
      --config-dir string   config directory (default $HEARTHROOM_CONFIG_DIR or the user config dir)
      --json                machine-readable JSON output
      --site string         community site (default from config or https://sukisuki.ai)
```

## See also

- [`hearthroom review`](/manual/review/) — Staff tools for card review (the server decides who may use them)
