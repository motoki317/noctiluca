# Model CLI reference

Flags, environment variables, and requirements for each CLI that [`model.command`](../configuration.md#model-command) can run. [Model CLIs](../models.md) shows a full setup for each.

## Claude Code

### Requirements

Claude Code 2.1.316 or newer, logged in with a Claude subscription. The main session and its workers use [noctiluca tool](cli.md#tool) from Bash. Workers receive read-only instructions, not a separate permission set.

### What the agent shares

By default, the agent uses your login, settings, rules (`CLAUDE.md`), and skills in `~/.claude`.

### --strict-mcp-config

Gives the agent no MCP servers from your own setup. Without it, the agent also gets your Claude Code MCP servers (from `~/.claude.json`, `.mcp.json`, and plugins) and your claude.ai connectors.

### --permission-mode default

Add it if your `permissions.defaultMode` setting is `plan`, `dontAsk`, or `auto`. Those modes block or deny some actions that noctiluca allows in `default` mode.

### CLAUDE_CONFIG_DIR

Gives the agent its own login, settings, and history. Set it in noctiluca's environment, and run `claude auth login` with the same value.

## FreeHand

### Requirements

FreeHand 0.1.2 or newer.

### FREEHAND_HOME

FreeHand's home directory (default `~/.freehand`), which holds its login, rules (`AGENTS.md`), skills, and MCP servers. The agent gets every MCP server in `$FREEHAND_HOME/config.json`. Set it with `env` in `model.command` or in noctiluca's environment. In Docker, the container's `~/.freehand` already belongs to the instance.

Give each noctiluca instance its own home. Each time noctiluca opens a session, it rewrites the `noctiluca` MCP entry in `$FREEHAND_HOME/config.json`. Two instances that share a home overwrite each other, and your own FreeHand sessions in that home see a server that answers HTTP 401.

### NOCTILUCA_HUB_BEARER

The token that FreeHand sends to noctiluca's tools. If you customize `shell_environment_policy`, keep this variable in the shell environment.

### model.command in the system prompt

noctiluca puts the whole `model.command` in the system prompt so that the agent can call FreeHand from bash. Keep API keys and other secrets in noctiluca's environment, not in `model.command`.

### ChatGPT sign-in terms

With a ChatGPT sign-in, FreeHand uses your plan under Section 3.1 of the [Sign in with ChatGPT Terms](https://openai.com/policies/sign-in-with-chatgpt-terms/), which states “Another user’s activity must not trigger requests to the authenticated user’s account.” and forbids “Using one user’s subscription to fulfill another user’s requests.” noctiluca does not enforce these terms. [`trust`](../configuration.md#trust) controls who can start turns.

## agy

### Requirements

agy (Antigravity CLI) 1.5.25 or newer and a Google AI Pro or Ultra subscription on a personal Google account. A Google Workspace account gets only agy's starter quota.

### acp

Runs agy's Agent Client Protocol server, which noctiluca drives. Keep `acp` right after `agy`, because agy rejects flags placed before it. The agent calls [noctiluca tool](cli.md#tool) through `run_command`.

### Flags that noctiluca appends

`--process-per-session` and `--add-dir`.

### --gemini-dir

The directory that agy uses instead of `~/.gemini`. agy keeps its rules, skills, and MCP servers in that directory, and no flag turns those MCP servers off. It keeps its login there too, or in the OS keyring when one is available. Do not link `mcp_config.json` or `plugins` into it, because they add MCP servers.

### --dangerously-skip-permissions

Skips agy's permission requests. noctiluca approves every request anyway.

### --disable-telemetry

Turns off telemetry for the agy processes that noctiluca starts. agy's Enable Telemetry setting, saved with your account, controls whether Google collects your interactions to improve Antigravity and its models.

### model.name for agy

A model name that `agy models` prints. Omit it for the account default.

### Project files

agy also reads `AGENTS.md` and `.agents/` (rules, skills, and MCP servers) in the workdir and each parent directory up to the root of the Git repository that contains it.

### Authentication required

If a turn fails with "Authentication required", log in again. The error message shows the command.

### Antigravity terms

Google's [Antigravity terms](https://antigravity.google/terms) allow running agy behind another interface through ACP, but forbid sharing, pooling, or reselling individual entitlements across multiple users. noctiluca does not endorse uses that violate a provider's terms. [`trust`](../configuration.md#trust) controls who can start turns.
