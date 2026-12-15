# Model CLIs

The `model` keys choose the CLI that runs the agent: [Claude Code](claude-code.md), [FreeHand](freehand.md), or [agy](agy.md). The setup on each page shares your rules and skills with the agent, but not your own MCP servers.

## model.type

`claude` (Claude Code), `freehand` (FreeHand), or `agy` (Antigravity CLI). Default `claude`. Changing `model.type` normally starts a fresh session. If you set `model.command`, update it when you change `model.type`.

## model.command

The CLI and your flags, as a YAML list:

```yaml
model:
  command:
    - claude
    - --strict-mcp-config
```

- noctiluca runs the command without a shell, so `~` and `$HOME` do not expand. noctiluca also appends the arguments it needs.
- If the first element contains `/` and is relative, noctiluca resolves it against the directory of the config file.
- If a wrapper filters environment variables, preserve `NOCTILUCA_HUB_URL` and `NOCTILUCA_HUB_BEARER` for the model and its shells so the agent can call noctiluca's tools.
- Default: the CLI named by `model.type` with no flags, or `agy acp` for agy.

## model.name

The model name that the CLI accepts, such as `opus`. Omit it to use the CLI's default. noctiluca passes it as `--model` to Claude Code and FreeHand, and selects it in the agy session.

## model.reasoning_effort

FreeHand only. noctiluca passes it as `--effort`. Setting it with another `model.type` is an error.

## model.workdir

The directory where the model runs. Default `work` in the directory of `database.path`. noctiluca creates it with mode 0700. It must not be `memory.dir`, sit inside `memory.dir`, or contain the config file, the database, token files, or `memory.dir`.
