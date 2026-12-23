# Model CLIs

`model` chooses the CLI that runs the agent. Each CLI's page explains the whole block: [Claude Code](claude-code.md), [FreeHand](freehand.md), or [agy](agy.md).

```yaml
model:
  type: claude  # default. Or freehand, agy
```

## model.type

When you change `model.type`, replace the other `model` keys too, because they apply only to one CLI. The agent normally starts a fresh session.
