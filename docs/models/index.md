# Model CLIs

`model` chooses the CLI that runs the agent. See [installation](../configuration.md#auto-install) and the settings for each CLI: [Claude Code](claude-code.md), [Codex](codex.md), [FreeHand](freehand.md), [agy](agy.md), [OpenCode](opencode.md), or [Pi](pi.md).

```yaml
model:
  type: claude  # or codex, freehand, agy, opencode, pi
```

When you change `model.type`, check that `command` and `name` apply to the new CLI. The agent normally starts a fresh session.
