# agy

## Requirements

agy (Antigravity CLI) 1.5.25 or newer and a Google AI Pro or Ultra subscription on a personal Google account. A Google Workspace account gets only agy's starter quota.

## Set up

Install agy, create a separate `--gemini-dir` with links to your rules and skills, and log in with a personal Google account:

```sh
curl -fsSL https://antigravity.google/cli/install.sh | bash
mkdir -p ~/.config/noctiluca/agy/config
ln -s ~/.gemini/config/AGENTS.md ~/.gemini/config/skills ~/.config/noctiluca/agy/config/
agy acp --gemini-dir $HOME/.config/noctiluca/agy --login
```

Skip any link target that you do not have, and link other rule or skill paths under `~/.gemini` at the same relative path. Then set `model`, replacing `/home/you` with your home directory:

```yaml
model:
  type: agy
  command:
    - agy
    - acp
    - --gemini-dir
    - /home/you/.config/noctiluca/agy
    - --dangerously-skip-permissions
    - --disable-telemetry
  name: gemini-4-hydrogen-low
```

[Model CLIs](index.md) explains the `model` keys that every CLI shares.

In Docker, run the install and `agy acp --login` in a container shell, skip the links, and remove `--gemini-dir` and its path from `model.command`.

## Flags and environment

### acp

Runs agy's Agent Client Protocol server, which noctiluca drives. Without `model.command`, noctiluca runs `agy acp`. Keep `acp` right after `agy`, because agy rejects flags placed before it. noctiluca appends `--process-per-session` and `--add-dir`.

### --gemini-dir

The directory that agy uses instead of `~/.gemini`. agy reads its rules, skills, and MCP servers from this directory, and no flag turns those MCP servers off. Do not link `mcp_config.json` or `plugins` into it, because they add MCP servers. agy also stores its login here, or in the OS keyring when one is available.

### --dangerously-skip-permissions

Skips agy's permission requests. noctiluca approves every request anyway.

### --disable-telemetry

Turns off telemetry for the agy processes that noctiluca starts.

### model.name

The model that noctiluca selects in the agy session, by a name that `agy models` prints. Default: the account's default model. Setting `model.name` with another `model.type` is an error.

### Project files

agy also reads `AGENTS.md` and `.agents/` (rules, skills, and MCP servers) in `model.workdir` and each parent directory up to the root of the Git repository that contains `model.workdir`.

## How it works with noctiluca

- agy inserts a message that arrives mid-turn after the current step.
- noctiluca [compacts](../overview.md#compaction) the session when the agent asks.
- agy does not report its background work. A [restart](../overview.md#shutdown-and-restart) between turns drops that work without notifying the agent.

## Terms

Google's [Antigravity terms](https://antigravity.google/terms) allow running agy behind another interface through ACP, but forbid sharing, pooling, or reselling individual entitlements across multiple users. noctiluca does not endorse uses that violate a provider's terms. [`trust`](../platforms/#trust) controls who can start turns.
