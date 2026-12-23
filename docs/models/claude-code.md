# Claude Code

## Requirements

Claude Code 2.1.316 or newer, logged in with a Claude subscription.

## Set up

Follow the [Quickstart](../quickstart.md) to install Claude Code, log in, and set this `model` configuration:

```yaml
model:
  command:
    - claude
    - --strict-mcp-config
```

[Model CLIs](index.md) explains the `model` keys that every CLI shares.

By default, the agent uses your login, settings, rules (`CLAUDE.md`), and skills in `~/.claude`.

## Flags and environment

### --strict-mcp-config

Prevents the agent from loading MCP servers from your own setup. Without it, the agent also gets your Claude Code MCP servers (from `~/.claude.json`, `.mcp.json`, and plugins) and your claude.ai connectors.

### --model and --effort {#model-and-effort}

Sets the model and the reasoning effort. Without them, Claude Code uses its own defaults and your settings. Add them to `model.command`:

```yaml
model:
  command:
    - claude
    - --strict-mcp-config
    - --model
    - opus
    - --effort
    - high
```

### --permission-mode default

Add this flag if your `permissions.defaultMode` setting is `plan`, `dontAsk`, or `auto`. Those modes block or deny some actions that noctiluca allows in `default` mode.

### CLAUDE_CONFIG_DIR

Gives the agent its own login, settings, and history. Set `CLAUDE_CONFIG_DIR` in noctiluca's environment, and run `claude auth login` with the same value.

## How it works with noctiluca

- Claude Code can read a message that arrives mid-turn after the current tool call.
- noctiluca [compacts](../overview.md#compaction) the session when the agent asks.
- Claude Code reports its background work, so after a [restart](../overview.md#shutdown-and-restart) noctiluca asks the agent to finish the work that stopped, even if no turn was running.
