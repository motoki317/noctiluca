# Running noctiluca

This guide sets up noctiluca as a Slack bot that drives Claude Code. Steps that differ by setup have two variants: **Binary** runs the release binary on your machine, and **Docker** runs the image `ghcr.io/motoki317/noctiluca`. Both variants keep the config, database, and memory in `~/.config/noctiluca`. The container mounts that directory as its home directory, so the tools that you install inside the container also stay there.

You need a Claude subscription and a Slack workspace where you can install an app. The binary variant also needs Git, and the Docker variant needs Docker.

## 1. Install noctiluca

**Binary.** Download `noctiluca_<version>_<os>_<arch>.tar.gz` (`linux/amd64`, `linux/arm64`, or `darwin/arm64`) from [Releases](https://github.com/motoki317/noctiluca/releases), extract `noctiluca`, and place it on your `PATH`. Then create `~/.config/noctiluca`:

```sh
mkdir -p ~/.config/noctiluca
```

**Docker.** Create `~/.config/noctiluca` and pull the image:

```sh
mkdir -p ~/.config/noctiluca
docker pull ghcr.io/motoki317/noctiluca
```

The container runs as UID 1000. If your UID (`id -u`) is not 1000, see [Docker](#docker) before step 2.

## 2. Install Claude Code and log in

noctiluca requires Claude Code CLI 2.1.316 or newer, logged in with a Claude subscription.

**Binary.** If you already use Claude Code, skip this step. The agent shares your existing Claude Code login and settings ([Model CLI](#model-cli) shows how to separate them). Otherwise, install Claude Code and log in:

```sh
curl -fsSL https://claude.ai/install.sh | bash
claude auth login
```

**Docker.** Open a shell in the container and run the same two commands. They install Claude Code into `~/.config/noctiluca/.local/bin` and save its login in `~/.config/noctiluca/.claude`.

```sh
docker run --rm -it -v ~/.config/noctiluca:/home/noctiluca ghcr.io/motoki317/noctiluca bash
# In the container:
curl -fsSL https://claude.ai/install.sh | bash
claude auth login
exit
```

`claude auth login` prints a URL. Open it in a browser, and paste the code if Claude Code asks for one.

## 3. Create a Slack app

Open [Create new app](https://api.slack.com/apps?new_app=1), choose to create the app from a manifest, paste the contents of [contrib/slack-app-manifest.yaml](../contrib/slack-app-manifest.yaml), and install the app to your workspace. In the app settings, open **OAuth & Permissions** and copy the Bot User OAuth Token (`xoxb-…`). Then open **Basic Information**, generate an app-level token (`xapp-…`) with the `connections:write` scope, and copy it.

## 4. Write the config

Save this as `~/.config/noctiluca/config.yaml`. Replace `U_OWNER_ID` with your Slack member ID (in Slack, open your profile, then the "⋮" (More) menu, then "Copy member ID").

```yaml
messaging:
  - name: slack
    type: slack
    owner: U_OWNER_ID
    slack:
      app_token: {env: SLACK_APP_TOKEN}
      bot_token: {env: SLACK_BOT_TOKEN}
    trust: {}
model:
  command:
    - claude
    - --strict-mcp-config
```

`trust: {}` lets only the owner start turns. Anyone who can start a turn can make the agent run shell commands, so read [Trust](design.md#trust) before you add others.

`model.command` is the Claude Code command that noctiluca runs. With `--strict-mcp-config`, the agent gets your rules and skills, but not your own MCP servers or claude.ai connectors ([Model CLI](#model-cli)).

Relative paths resolve against the config file, so the database (`noctiluca.db`), memory directory (`memory/`), and model working directory (`work/`) also land in `~/.config/noctiluca`. [config.example.yaml](../config.example.yaml) documents every key.

## 5. Run

Export the tokens from step 3:

```sh
export SLACK_APP_TOKEN=xapp-...
export SLACK_BOT_TOKEN=xoxb-...
```

**Binary.**

```sh
noctiluca --config ~/.config/noctiluca/config.yaml run
```

**Docker.** `-e NAME` passes each exported token into the container. Without `--init`, processes that the agent's commands leave behind remain as zombies.

```sh
docker run --rm -it --init -e SLACK_APP_TOKEN -e SLACK_BOT_TOKEN \
  -v ~/.config/noctiluca:/home/noctiluca ghcr.io/motoki317/noctiluca
```

noctiluca runs in the foreground and logs to stderr. DM the bot in Slack to start a turn. Ctrl-C stops noctiluca, the model CLI, and the commands that it started.

Next, [run noctiluca as a service](#run-as-a-service) and [set up its memory](#memory). The appendix also covers Discord, traQ, FreeHand, agy, and MCP servers.

## Appendix

### Build from source

```sh
nix build            # Linux only. Writes ./result/bin/noctiluca
# or, with Go 1.26.10 or newer:
go build -o bin/noctiluca ./cmd/noctiluca
```

To build the image locally, run `docker build -t ghcr.io/motoki317/noctiluca .`.

### Model CLI

`model.command` is a YAML list: the model CLI followed by the flags you choose. noctiluca runs it without a shell, so `~` and `$HOME` do not expand. noctiluca appends only the arguments it needs to drive the CLI, so your flags decide what the agent shares with your own CLI setup: login, rules, skills, and MCP servers. The setups below share your rules and skills, and give the agent no MCP servers beyond noctiluca's tools and `mcp_servers`.

**Claude Code.** The `model.command` from the quick start (`claude --strict-mcp-config`) shares your login, settings, rules (`CLAUDE.md`), and skills in `~/.claude`. Without `--strict-mcp-config`, the agent also gets your Claude Code MCP servers (from `~/.claude.json`, `.mcp.json`, and plugins) and your claude.ai connectors. The agent also follows your `permissions.defaultMode` setting. If it is `plan`, `dontAsk`, or `auto`, add `--permission-mode default` to `model.command`. Those modes block or deny some actions that noctiluca allows in `default` mode. To give the agent its own Claude Code login, settings, and history, set `CLAUDE_CONFIG_DIR` in noctiluca's environment and run `claude auth login` with the same `CLAUDE_CONFIG_DIR`.

**FreeHand.** noctiluca also runs FreeHand 0.1.2 or newer. Install it with `curl -LsSf https://raw.githubusercontent.com/microsoft/FreeHand/main/install.sh | sh` (in a container shell for Docker).

FreeHand keeps its login, rules (`AGENTS.md`), skills, and MCP servers in one home directory, `FREEHAND_HOME` (default `~/.freehand`). Give each noctiluca instance its own home. Each time noctiluca opens a session, it rewrites the `noctiluca` MCP entry in `$FREEHAND_HOME/config.json` with the current tool hub URL. Two instances sharing a home overwrite each other, and your own FreeHand sessions in that home see a server that answers HTTP 401. FreeHand also gives the agent every other MCP server in `$FREEHAND_HOME/config.json`.

To share your rules and skills, link them into a new home, and log in with that home:

```sh
mkdir ~/.config/noctiluca/freehand
ln -s ~/.freehand/AGENTS.md ~/.freehand/skills ~/.config/noctiluca/freehand/
FREEHAND_HOME=$HOME/.config/noctiluca/freehand freehand login
```

Then set `model.type` and `model.command` in `config.yaml`, replacing `/home/you` with your home directory path. You can set `FREEHAND_HOME` in noctiluca's service environment instead of using `env` in `model.command`.

```yaml
model:
  type: freehand
  command:
    - env
    - FREEHAND_HOME=/home/you/.config/noctiluca/freehand
    - freehand
```

Keep secrets such as API keys out of `model.command`, and set them in noctiluca's service environment instead. noctiluca includes the whole `model.command` in the system prompt so the agent can call FreeHand from bash.

In Docker, skip the links and omit `model.command`. Without `model.command`, noctiluca runs `freehand` with no flags. The container's `~/.freehand` already belongs to this instance. Log in as the last item below shows.

- Keep `NOCTILUCA_HUB_BEARER` in the shell environment if you customize `shell_environment_policy`.
- With a ChatGPT sign-in, FreeHand uses your plan under Section 3.1 of the [Sign in with ChatGPT Terms](https://openai.com/policies/sign-in-with-chatgpt-terms/), which states “Another user’s activity must not trigger requests to the authenticated user’s account.” and forbids “Using one user’s subscription to fulfill another user’s requests.” noctiluca does not enforce these terms. `trust` controls who can start turns.
- In Docker, the ChatGPT sign-in redirects the browser to `127.0.0.1:1455` in the container. Run the login with [host networking](#docker) and open the printed URL in a host browser:

  ```sh
  docker run --rm -it --network host -v ~/.config/noctiluca:/home/noctiluca ghcr.io/motoki317/noctiluca freehand login --no-browser
  ```

**agy.** noctiluca also runs agy (Antigravity CLI) 1.5.25 or newer, which uses a Google AI Pro or Ultra subscription for Gemini models. noctiluca drives `agy acp`, agy's Agent Client Protocol server. Install agy with `curl -fsSL https://antigravity.google/cli/install.sh | bash` (in a container shell for Docker).

agy keeps its rules, skills, and MCP servers in `~/.gemini`, and no flag turns off the MCP servers there. It keeps its login there too, or in the OS keyring when one is available. To share only your rules and skills, create a separate directory for `--gemini-dir` and link your rules and skills into it. Then log in with that directory using a personal Google account. Google AI Pro and Ultra work only with personal accounts, so a Google Workspace account gets only agy's starter quota.

```sh
mkdir -p ~/.config/noctiluca/agy/config
ln -s ~/.gemini/config/AGENTS.md ~/.gemini/config/skills ~/.config/noctiluca/agy/config/
agy acp --gemini-dir $HOME/.config/noctiluca/agy --login
```

The `ln` command links the default rules file and skills directory. Skip any that you do not have, and link other rule or skill paths under `~/.gemini`, such as `~/.gemini/config/rules`, at the same relative path. Do not link `mcp_config.json` or `plugins`, because they add MCP servers.

Then set `model` in `config.yaml`, replacing `/home/you` with your home directory path. Set `model.name` to a model name that `agy models` prints, or omit it to use the account default.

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

- Keep `acp` right after `agy`, because agy rejects flags placed before it. noctiluca appends `--process-per-session` and `--add-dir`.
- noctiluca approves every permission request from agy. `--dangerously-skip-permissions` skips those requests.
- `--disable-telemetry` turns off telemetry for the agy processes that noctiluca starts. agy's Enable Telemetry setting, which agy saves with your account, controls whether Google collects your interactions to improve Antigravity and its models.
- agy also reads `AGENTS.md` and `.agents/` (rules, skills, and MCP servers) in the workdir and in each parent directory up to the root of the Git repository that contains the workdir.
- If a turn fails with "Authentication required", log in again. The error message shows the login command.
- In Docker, skip the links and remove `--gemini-dir` and its path from `model.command`. The container's `~/.gemini` already belongs to this instance. Log in with `agy acp --login` in a container shell.
- Google's [Antigravity terms](https://antigravity.google/terms) allow running agy behind another interface through ACP, but forbid sharing, pooling, or reselling individual entitlements across multiple users. noctiluca does not endorse uses that violate a provider's terms. `trust` controls who can start turns.

### Discord and traQ

Create the bot below instead of step 3, and replace the Slack entry in step 4 with a `discord` or `traq` entry from [config.example.yaml](../config.example.yaml).

**Discord.** Create an application with a bot and keep its token:

- Enable the Message Content intent. Enable the Server Members intent too if you trust Discord roles (`trust.groups`).
- Disable Public Bot so others cannot add the bot to their servers.
- Invite the bot with the `bot` scope and these permissions: View Channels, Send Messages, Send Messages in Threads, Create Public Threads, Read Message History, Add Reactions, Attach Files, and Embed Links.
- After inviting, restrict View Channels to the channels where the bot works, because a message in any visible channel can start a turn.

**traQ.** Create a bot in WebSocket mode, keep its access token, and subscribe it to these events:

```
MESSAGE_CREATED  MENTION_MESSAGE_CREATED  MESSAGE_UPDATED  MESSAGE_DELETED
DIRECT_MESSAGE_CREATED  DIRECT_MESSAGE_UPDATED  DIRECT_MESSAGE_DELETED
BOT_MESSAGE_STAMPS_UPDATED
```

Use each Discord or traQ bot token in one `messaging` entry of one running noctiluca only. Both platforms send each event to every connection of a token, so a second connection answers every message again.

### Config

- Write each token as `{env: NAME}` (read from environment variable `NAME`) or `{file: path}` (read from that file, with no environment variable needed).
- Environment variables prefixed with `NOCTILUCA_` override config keys (for example, `NOCTILUCA_LOG_LEVEL` sets `log.level`). `model.command` is the exception because it is a list.

### Run as a service

The service manager must put Git and the model CLI on `PATH` (or put the model CLI's absolute path first in `model.command`) and provide every `{env: NAME}` token.

**systemd (Linux).** Put these files in place:

| What | Where |
|---|---|
| the binary | `~/.local/bin/noctiluca` |
| [contrib/noctiluca.service](../contrib/noctiluca.service) | `~/.config/systemd/user/noctiluca.service` |
| environment file (mode 0600) with an unquoted `NAME=value` line for each `{env: NAME}` token | `~/.config/noctiluca/environment` |

A user unit does not read your login shell's `PATH`. Add any missing directory for Git or the model CLI to the `PATH` line in the unit. Then start the service and follow its log:

```sh
systemctl --user daemon-reload
systemctl --user enable --now noctiluca.service
journalctl --user -u noctiluca.service -f
```

**launchd (macOS).** Put the binary at `~/.local/bin/noctiluca` and [contrib/noctiluca.plist](../contrib/noctiluca.plist) at `~/Library/LaunchAgents/noctiluca.plist`, replacing each `/Users/you` with your home directory path.

launchd has no environment file. Write each token in the config as `{file: path}` with mode 0600 (for example, `{file: slack-bot-token}` reads `~/.config/noctiluca/slack-bot-token`). launchd does not read your login shell's `PATH` either. Add any missing directory for Git or the model CLI to the `PATH` in the plist. Then load the agent and follow its log:

```sh
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/noctiluca.plist
tail -f ~/Library/Logs/noctiluca.log
```

To restart noctiluca, run `launchctl kickstart -k gui/$(id -u)/noctiluca`. If noctiluca crashes under launchd, the model CLI and the commands it started can keep running, because noctiluca starts each in its own process group and launchd cleans up only noctiluca's group.

**Docker.** Write the environment file as for systemd, then start the container in the background:

```sh
docker run -d --name noctiluca --init --restart unless-stopped -e TZ=Asia/Tokyo \
  --env-file ~/.config/noctiluca/environment \
  -v ~/.config/noctiluca:/home/noctiluca ghcr.io/motoki317/noctiluca
docker logs -f noctiluca
```

- `-e TZ=` sets the container time zone (default UTC) shown to the agent on each input. Replace `Asia/Tokyo` with your zone.
- `--restart unless-stopped` restarts the container on exit and on Docker daemon startup, unless you stopped it with `docker stop noctiluca`.
- After editing `config.yaml` or `owner/`, run `docker restart noctiluca`.
- To upgrade noctiluca, run `docker pull ghcr.io/motoki317/noctiluca`, remove the container with `docker rm -f noctiluca`, and run the `docker run -d` command above again. To upgrade the model CLI, run `claude update`, `freehand update`, or `agy update` in a container shell.

### Memory

The memory directory (`memory.dir`) is a Git repository that noctiluca creates on the first run.

- **Your files.** Write who the agent is and who you are in `owner/` (for example `owner/soul.md` and `owner/user.md`). Every file in `owner/` loads into the system prompt, and edits take effect after you restart noctiluca. noctiluca tells the agent to leave `owner/` alone, and the agent owns every other file.
- **Backup.** Add a private Git remote that the Unix user of noctiluca can push to without a prompt: in `memory.dir`, run `git remote add origin <url>` and `git push -u origin HEAD`. The agent pushes after each commit. When the remote rejects a push, the agent overwrites the remote with its local history (`git push --force-with-lease`), dropping commits pushed from elsewhere. Edit and commit `owner/` directly in `memory.dir`, not in another clone or a web editor.
- **Your own steps.** The heartbeat makes the agent check its open work every `heartbeat.interval` (1h by default). To add steps to the heartbeat or nightly rest, write them in `procedures/heartbeat.md` or `procedures/rest.md` in `memory.dir`. Name a section of the shipped procedure ([heartbeat.md](../pkg/usecase/memory/heartbeat.md), [rest.md](../pkg/usecase/memory/rest.md)), or quote the sentence that your step replaces.

### MCP servers

`noctiluca --config ~/.config/noctiluca/config.yaml mcp-login <name>` logs in to one `mcp_servers` entry ([config.example.yaml](../config.example.yaml)). Restart noctiluca afterward. By default, `mcp-login` registers noctiluca dynamically with the authorization server. A server that forbids dynamic registration requires a client that you register yourself and set in `mcp_servers` with `client_id`, `client_secret`, and `authorization_server`.

Register the client as a desktop or native app with no redirect URI. `mcp-login` receives the redirect at `http://127.0.0.1:<random port>/callback`, and only a desktop or native client accepts any loopback port. Open the login URL in a browser that can reach that address (typically on the same machine). In Docker, run `mcp-login` with [host networking](#docker), and pass `--env-file` if `client_secret` uses `{env: NAME}`:

```sh
docker run --rm -it --network host -v ~/.config/noctiluca:/home/noctiluca ghcr.io/motoki317/noctiluca noctiluca mcp-login <name>
```

**Google Workspace.** Google's MCP servers require a client that you register ([Google's guide](https://developers.google.com/workspace/guides/configure-mcp-servers)):

- Create a Desktop app client with **Use this client for an AI-powered agent** selected. For personal accounts, the guide's Quick setup for personal use creates this client and enables the APIs and MCP services on one page (verify that the option is selected). Quick setup logins do not expire after 7 days, unlike External apps in Testing status. In a Google Workspace organization, an administrator might still need to allow restricted scopes, such as those of Gmail.
- Set `authorization_server: https://accounts.google.com`.
- Set `scopes`. Without `scopes`, `mcp-login` requests every scope the server lists. For Gmail, that includes sending mail and full mailbox access (`https://mail.google.com/`).
- Use the `/mcp/v1` URLs from Google's guide, such as `https://gmailmcp.googleapis.com/mcp/v1`. Gmail asks you to approve reads of mail that Google marks as external, such as a GitHub notification. noctiluca passes the request to the model, which asks you in chat and retries the tool call once you allow it. Google, not noctiluca, keeps **Always allow this tool**, so later calls with the same login might read external mail without asking, including from other programs. noctiluca tells the model to leave each answer to you, but the model can answer by itself ([Trust](design.md#trust)).
- Google's guide requires membership in the [Google Workspace Developer Preview Program](https://developers.google.com/workspace/preview). Without it, Google might reject each tool call with this error: `Access to this tool requires that your Google Cloud project (<number>) is enrolled in the Google Workspace Developer Preview Program`.

### Docker

The image contains noctiluca, Git, curl, and CA certificates for `linux/amd64` and `linux/arm64`. Each release publishes it under its version tag (such as `v1.2.3`) and as `latest`. It runs noctiluca as user `noctiluca` (UID 1000, GID 1000) with home and working directory `/home/noctiluca`, and its `PATH` starts with `/home/noctiluca/.local/bin`.

- **Ownership.** UID 1000 must own the mounted directory and its files. If your UID is not 1000, run `sudo chown -R 1000:1000 ~/.config/noctiluca` before step 2. After that, when you write files in `~/.config/noctiluca`, use `sudo` and run the same `chown` command again.
- **Tools.** The agent can run the tools in the image, Debian base commands such as bash, and anything in `.local/bin` of the mounted directory. Download other tools (such as `gh` or `jq`) into `.local/bin`, as step 2 does for Claude Code. If a tool needs `apt-get`, such as `openssh-client` for SSH memory backup, build your own image `FROM ghcr.io/motoki317/noctiluca`. SSH memory backup also requires a key in `.ssh` of the mounted directory.
- **Events.** `events.listen` must be `127.0.0.1:<port>` ([Events](events.md)), which is the container's loopback address, so `-p` cannot publish it. Run senders inside the container, or start the container with host networking.
- **Host networking.** `--network host` works on Docker Engine on Linux. Docker Desktop 4.34 and newer supports it after you sign in to a Docker account and enable **Enable host networking** under **Settings** > **Resources** > **Network**. It does not work with Enhanced Container Isolation ([Docker's guide](https://docs.docker.com/engine/network/drivers/host/)).
