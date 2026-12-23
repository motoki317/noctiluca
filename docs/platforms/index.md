# Chat platforms

`messaging` has one entry per chat bot. Each platform's page explains the whole entry: [Slack](slack.md), [Discord](discord.md), or [traQ](traq.md).

```yaml
messaging:
  - name: team     # you choose it
    type: slack    # or discord, traq
```

## name

`name` must be unique and match `^[a-z][a-z0-9_]*$`. Tools for this entry start with `name` (for example, `team_send`). Renaming an entry detaches its history.

## type

`slack`, `discord`, or `traq`.
