# Model CLIs

The `model` keys choose the CLI that runs the agent: [Claude Code](claude-code.md), [FreeHand](freehand.md), or [agy](agy.md). Each page shows a complete `model` config, the CLI's flags, and how to choose the model. The setup there shares your rules and skills with the agent, but not your own MCP servers.

## model.type

`claude` (Claude Code), `freehand` (FreeHand), or `agy` (Antigravity CLI). Default `claude`. Changing `model.type` normally starts a fresh session. If you set `model.command`, update it when you change `model.type`.

## model.command

The CLI and your flags, as a YAML list of strings. Default: the CLI that `model.type` names, without flags.

- noctiluca runs the command without a shell, so `~` and `$HOME` do not expand. noctiluca also appends the arguments it needs.
- If the first element contains `/` and is relative, noctiluca resolves it against the directory of the config file.
- If a wrapper filters environment variables, preserve `NOCTILUCA_HUB_URL` and `NOCTILUCA_HUB_BEARER` for the model and its shells so the agent can call noctiluca's tools.

## model.workdir

The directory where the model runs. Default `work` in the directory of `database.path`. noctiluca creates it with mode 0700.
