# Model CLIs

noctiluca drives one of three CLIs. [`model.command`](configuration.md#model-command) holds the CLI and your flags, and those flags decide what the agent shares with your own CLI setup: login, rules, skills, and MCP servers. Each setup below shares your rules and skills, and gives the agent no MCP servers beyond noctiluca's tools and [`mcp_servers`](configuration.md#mcp-servers).

## Claude Code

noctiluca requires Claude Code 2.1.316 or newer, logged in with a Claude subscription.

```yaml
model:
  command:
    - claude
    - --strict-mcp-config
```

- This shares your login, settings, rules (`CLAUDE.md`), and skills in `~/.claude`.
- Without `--strict-mcp-config`, the agent also gets your Claude Code MCP servers (from `~/.claude.json`, `.mcp.json`, and plugins) and your claude.ai connectors.
- If your `permissions.defaultMode` is `plan`, `dontAsk`, or `auto`, add `--permission-mode default`. Those modes block or deny some actions that noctiluca allows in `default` mode.
- To give the agent its own login, settings, and history, set `CLAUDE_CONFIG_DIR` in noctiluca's environment and run `claude auth login` with the same `CLAUDE_CONFIG_DIR`.

## FreeHand

noctiluca requires FreeHand 0.1.2 or newer.

```sh
curl -LsSf https://raw.githubusercontent.com/microsoft/FreeHand/main/install.sh | sh
```

FreeHand keeps its login, rules (`AGENTS.md`), skills, and MCP servers in one home directory, `FREEHAND_HOME` (default `~/.freehand`). Give each noctiluca instance its own home: each time noctiluca opens a session, it rewrites the `noctiluca` MCP entry in `$FREEHAND_HOME/config.json`. Two instances that share a home overwrite each other, and your own FreeHand sessions in that home see a server that answers HTTP 401. The agent also gets every other MCP server in that `config.json`.

Link your rules and skills into a new home, and log in with it:

```sh
mkdir ~/.config/noctiluca/freehand
ln -s ~/.freehand/AGENTS.md ~/.freehand/skills ~/.config/noctiluca/freehand/
FREEHAND_HOME=$HOME/.config/noctiluca/freehand freehand login
```

Then set `model`, replacing `/home/you` with your home directory:

```yaml
model:
  type: freehand
  command:
    - env
    - FREEHAND_HOME=/home/you/.config/noctiluca/freehand
    - freehand
```

- You can set `FREEHAND_HOME` in noctiluca's service environment instead of using `env`.
- noctiluca puts the whole `model.command` in the system prompt so that the agent can call FreeHand from bash. Keep API keys and other secrets in the service environment, not in `model.command`.
- Keep `NOCTILUCA_HUB_BEARER` in the shell environment if you customize `shell_environment_policy`.
- In Docker, skip the links, keep `model.type: freehand`, and omit `model.command`. The container's `~/.freehand` already belongs to this instance. The ChatGPT sign-in redirects the browser to `127.0.0.1:1455` in the container, so log in with [host networking](docker.md#host-networking) and open the printed URL in a host browser:

  ```sh
  docker run --rm -it --network host -v ~/.config/noctiluca:/home/noctiluca \
    ghcr.io/motoki317/noctiluca freehand login --no-browser
  ```

With a ChatGPT sign-in, FreeHand uses your plan under Section 3.1 of the [Sign in with ChatGPT Terms](https://openai.com/policies/sign-in-with-chatgpt-terms/), which states “Another user’s activity must not trigger requests to the authenticated user’s account.” and forbids “Using one user’s subscription to fulfill another user’s requests.” noctiluca does not enforce these terms. [`trust`](configuration.md#trust) controls who can start turns.

## agy

noctiluca requires agy (Antigravity CLI) 1.5.25 or newer and a Google AI Pro or Ultra subscription on a personal Google account. A Google Workspace account gets only agy's starter quota. noctiluca drives `agy acp`, agy's Agent Client Protocol server.

```sh
curl -fsSL https://antigravity.google/cli/install.sh | bash
```

agy keeps its rules, skills, and MCP servers in `~/.gemini`, and no flag turns those MCP servers off. Create a separate `--gemini-dir`, link only your rules and skills into it, and log in with it:

```sh
mkdir -p ~/.config/noctiluca/agy/config
ln -s ~/.gemini/config/AGENTS.md ~/.gemini/config/skills ~/.config/noctiluca/agy/config/
agy acp --gemini-dir $HOME/.config/noctiluca/agy --login
```

Skip any link target that you do not have. Link other rule or skill paths under `~/.gemini`, such as `~/.gemini/config/rules`, at the same relative path. Do not link `mcp_config.json` or `plugins`, because they add MCP servers.

Then set `model`, replacing `/home/you` with your home directory:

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
  name: gemini-4-hydrogen-low  # a name that `agy models` prints. Omit for the account default.
```

- Keep `acp` right after `agy`, because agy rejects flags placed before it. noctiluca appends `--process-per-session` and `--add-dir`.
- noctiluca approves every permission request from agy. `--dangerously-skip-permissions` skips those requests.
- `--disable-telemetry` turns off telemetry for the agy processes that noctiluca starts. agy's Enable Telemetry setting, saved with your account, controls whether Google collects your interactions to improve Antigravity and its models.
- agy also reads `AGENTS.md` and `.agents/` (rules, skills, and MCP servers) in the workdir and each parent directory up to the root of the Git repository that contains it.
- If a turn fails with "Authentication required", log in again. The error message shows the command.
- In Docker, skip the links and remove `--gemini-dir` and its path from `model.command`. The container's `~/.gemini` already belongs to this instance. Log in with `agy acp --login` in a container shell.

Google's [Antigravity terms](https://antigravity.google/terms) allow running agy behind another interface through ACP, but forbid sharing, pooling, or reselling individual entitlements across multiple users. noctiluca does not endorse uses that violate a provider's terms. [`trust`](configuration.md#trust) controls who can start turns.
