# Chat platforms

`messaging` has one entry per chat bot. Each platform's page explains the whole entry: [Slack](slack.md), [Discord](discord.md), or [traQ](traq.md).

```yaml
messaging:
  - name: team   # you choose it
    type: slack  # or discord, traq
```

`name` must be unique and match `^[a-z][a-z0-9_]*$`. The agent's tools for this entry start with it, such as `team_send`. Renaming an entry detaches its history.
