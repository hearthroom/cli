---
slug: "review/game"
command: "hearthroom review game"
short: "Confirm or deny a game declaration after playing the submitted version"
parent: "review"
---

# hearthroom review game

Confirm or deny a game declaration after playing the submitted version

## Usage

```
hearthroom review game <card> [flags]
```

## Commands

- [`hearthroom review game queue`](/manual/review/game/queue/) — List game cards awaiting manual play review
- [`hearthroom review game show`](/manual/review/game/show/) — Read a game's version, generation and review status

## Options

```
      --confirm             confirm the game declaration
      --deny                deny the game declaration
      --generation string   submit generation returned by review game show
      --reason string       reason recorded in the review
      --version-id string   submitted version returned by review game show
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
