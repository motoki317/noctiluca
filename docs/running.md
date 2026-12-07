# Running noctiluca

Anyone who can message the agent can make it run shell commands as your Unix user. Read [Trust](design.md#trust) before you connect it to a shared workspace.

## 1. Install

Download an archive for Linux or macOS from [Releases](https://github.com/motoki317/noctiluca/releases), or build the binary:

```sh
nix build            # Linux only. Writes ./result/bin/noctiluca
# or, with Go 1.26.10 or newer:
go build -o bin/noctiluca ./cmd/noctiluca
```

To run noctiluca in a container instead, see [Docker](#docker).

## 2. Install Git and a model CLI

noctiluca needs Git and one model CLI:

- Claude Code CLI 2.1.316 or newer, logged in with a Claude subscription.
- FreeHand 0.1.2 or newer, logged in with `freehand login`.

Claude Code uses `~/.claude` by default and shares your login, settings, and history.
To give Claude Code its own home, set `CLAUDE_CONFIG_DIR` in noctiluca's environment.
With Claude Code, the agent gets its external MCP servers only from `mcp_servers` in noctiluca's config.

Give each noctiluca instance using FreeHand its own `FREEHAND_HOME`. Set it to the same absolute path when you run `freehand login` and in noctiluca's environment. Each time noctiluca opens a session, it writes the `noctiluca` MCP entry to `$FREEHAND_HOME/config.json` with the current tool hub URL. Two instances sharing a home overwrite each other's entry. If you share that home with your own FreeHand sessions, they list a server that answers them with HTTP 401. FreeHand also exposes every other MCP server configured in that file. Keep `NOCTILUCA_HUB_BEARER` in the shell environment if you customize FreeHand's `shell_environment_policy`.

With a ChatGPT sign-in, FreeHand uses your plan through Sign in with ChatGPT. Section 3.1 of the [Sign in with ChatGPT Terms](https://openai.com/policies/sign-in-with-chatgpt-terms/) says “Another user’s activity must not trigger requests to the authenticated user’s account.” It also forbids “Using one user’s subscription to fulfill another user’s requests.” noctiluca does not enforce these terms. The `trust` settings decide who can start turns.

## 3. Create a chat bot

Each platform gives you tokens. You put them in the config in step 4.

**Slack.** Create an app from [contrib/slack-app-manifest.yaml](../contrib/slack-app-manifest.yaml) and install it to your workspace. Keep its bot token. In the app's settings, generate an app-level token with the `connections:write` scope.

**Discord.** Create an application with a bot, and keep the bot's token.

- Turn on the Message Content intent. Turn on the Server Members intent too if you plan to trust Discord roles (`trust.groups` in the config).
- Turn off Public Bot, so that others cannot add the bot to their servers.
- Invite the bot with the `bot` scope and these permissions: View Channels, Send Messages, Send Messages in Threads, Create Public Threads, Read Message History, Add Reactions, Attach Files, and Embed Links.
- After the invite, restrict View Channels to the channels where the bot works, because a message in any channel that the bot sees can start a turn.

**traQ.** Create a bot in WebSocket mode, and keep its access token. Subscribe the bot to these events:

```
MESSAGE_CREATED  MENTION_MESSAGE_CREATED  MESSAGE_UPDATED  MESSAGE_DELETED
DIRECT_MESSAGE_CREATED  DIRECT_MESSAGE_UPDATED  DIRECT_MESSAGE_DELETED
BOT_MESSAGE_STAMPS_UPDATED
```

Use each Discord or traQ bot token in one `messaging` entry of one running noctiluca only. Both platforms send each event to every connection of a token, so a second connection answers every message again.

## 4. Configure

Copy [config.example.yaml](../config.example.yaml) to `config.yaml` and edit it. Its comments explain every key.

## 5. Run

```sh
noctiluca --config config.yaml run
```

noctiluca runs in the foreground and writes its log to stderr. Ctrl-C or SIGTERM stops it. Before it exits, it stops the model CLI and the commands that it started.

The shell or the service manager that starts noctiluca must provide these:

- Git and the model CLI on `PATH`. To run a model CLI that is not on `PATH`, set `model.executable` to its path.
- An environment variable for each token that the config writes as `{env: NAME}`. noctiluca reads a token written as `{file: path}` from that file, so that token needs no environment variable.

Relative paths in the config resolve against the config file, not against the current directory.

A service manager can start noctiluca when you log in and restart it when it fails. The two examples below are for reference.

### systemd user service (Linux)

To run noctiluca as a systemd user service, put these files in place:

| What | Where |
|---|---|
| the binary | `~/.local/bin/noctiluca` |
| `config.yaml` | `~/.config/noctiluca/config.yaml` |
| [contrib/noctiluca.service](../contrib/noctiluca.service) | `~/.config/systemd/user/noctiluca.service` |
| an environment file, mode 0600, with a `NAME=value` line for each token that the config reads from the environment | `~/.config/noctiluca/environment` |

If you keep the paths from `config.example.yaml`, the database, the memory directory, and the model's working directory also land in `~/.config/noctiluca/`.

A user unit does not read the `PATH` of your login shell. If Git or the model CLI is in a directory that is missing from the `PATH` line of the unit, add that directory to the line.

Then reload the unit files, enable and start the service, and follow its log:

```sh
systemctl --user daemon-reload
systemctl --user enable --now noctiluca.service
journalctl --user -u noctiluca.service -f
```

### launchd agent (macOS)

To run noctiluca as a launchd agent, put these files in place:

| What | Where |
|---|---|
| the binary | `~/.local/bin/noctiluca` |
| `config.yaml` | `~/.config/noctiluca/config.yaml` |
| [contrib/noctiluca.plist](../contrib/noctiluca.plist), with each `/Users/you` replaced by the absolute path of your home directory | `~/Library/LaunchAgents/noctiluca.plist` |

launchd has nothing like the environment file of the systemd unit. Instead, write each token in the config as `{file: path}`, and give each token file mode 0600. For example, `{file: slack-bot-token}` reads `~/.config/noctiluca/slack-bot-token`.

launchd does not read the `PATH` of your login shell either. If Git or the model CLI is in a directory that is missing from the `PATH` of the plist, add that directory there.

Then load the agent, which also starts noctiluca, and follow its log:

```sh
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/noctiluca.plist
tail -f ~/Library/Logs/noctiluca.log
```

To restart noctiluca, run `launchctl kickstart -k gui/$(id -u)/noctiluca`.

If noctiluca crashes under launchd, the model CLI and the commands that it started can keep running after it exits. noctiluca starts each of them in a process group of its own, and launchd cleans up only the process group of noctiluca. This does not happen when launchd stops noctiluca. launchd sends SIGTERM, and noctiluca stops those processes before it exits. It does not happen under systemd either, because `KillMode=control-group` in the unit stops every process that noctiluca started.

## 6. Set up memory

The memory directory (`memory.dir`) is a Git repository that noctiluca creates on the first run.

- **Your files.** Write who the agent is and who you are in `owner/`, for example `owner/soul.md` and `owner/user.md`. Every file in `owner/` loads into the system prompt. An edit takes effect after you restart noctiluca. noctiluca tells the agent to leave `owner/` alone, and the agent owns every other file.
- **Backup.** Add a private Git remote that the Unix user of noctiluca can push to without a prompt: in the memory directory, run `git remote add origin <url>` and `git push -u origin HEAD`. The agent then pushes after each commit. When the remote rejects a push, the agent overwrites the remote with its local history, so a commit that anything else pushed is lost. Edit and commit `owner/` in the memory directory, not in another clone or a web editor.
- **Your own steps.** The heartbeat makes the agent check its open work every hour. To add steps to the heartbeat or to the nightly rest, write them in `procedures/heartbeat.md` or `procedures/rest.md` in the memory directory. Say where each step fits: name a section of the shipped procedure ([heartbeat.md](../pkg/usecase/memory/heartbeat.md), [rest.md](../pkg/usecase/memory/rest.md)), or quote the sentence that your step replaces.

## 7. Register an OAuth client for an MCP server

`noctiluca mcp-login <name>` logs in to the server of one `mcp_servers` entry (see [config.example.yaml](../config.example.yaml)). It registers noctiluca as an OAuth client of the server's authorization server on its own. A server that does not allow this registration needs a client that you register yourself. Put that client in the server's `mcp_servers` entry as `client_id`, `client_secret`, and `authorization_server`.

Register the client as a desktop or native app, with no redirect URI. `mcp-login` receives the browser's redirect at `http://127.0.0.1:<random port>/callback`, and only such a client accepts any loopback port. Open the login URL in a browser that can reach that address, which usually means a browser on the same machine.

**Google Workspace.** Google's MCP servers need a client that you register ([Google's guide](https://developers.google.com/workspace/guides/configure-mcp-servers)):

- Create a client of type Desktop app with **Use this client for an AI-powered agent** selected. For your own account, the guide's Quick setup for personal use does this in one page: open its Desktop app link and check that the option is selected. It also enables the APIs and MCP services. Logins with a Quick setup client do not expire after 7 days, unlike those with the client of an External app in Testing status. In a Google Workspace organization, an administrator might still need to allow restricted scopes, such as those of Gmail.
- Set `authorization_server: https://accounts.google.com`.
- Set `scopes`. Without them, `mcp-login` asks for every scope that the server lists. For Gmail, that list includes sending mail and full access to the mailbox (`https://mail.google.com/`).
- Use the `/mcp/v1` URLs in Google's guide, such as `https://gmailmcp.googleapis.com/mcp/v1`. Gmail asks you to approve reads of mail that Google marks as external, such as a GitHub notification. noctiluca passes the request to the model, which asks you in chat and, when you allow the read, calls the tool again with your answer. Google, not noctiluca, keeps an answer of **Always allow this tool**, so later calls of that tool with the same login might read external mail without a request, also from other programs. noctiluca tells the model to leave each answer to you, but the model can answer by itself ([Trust](design.md#trust)).
- Google's guide lists membership in the [Google Workspace Developer Preview Program](https://developers.google.com/workspace/preview) as a prerequisite. Without it, Google might reject each tool call with this error: `Access to this tool requires that your Google Cloud project (<number>) is enrolled in the Google Workspace Developer Preview Program`.

## Docker

The steps below replace step 1, the installation in step 2, and step 5. The rest of step 2 and steps 3, 4, 6, and 7 still apply, with the exceptions under [Limits](#limits).

The image `ghcr.io/motoki317/noctiluca` holds noctiluca, Git, and CA certificates for linux/amd64 and linux/arm64. Each release publishes the image under its version tag, such as `v1.2.3`, and as `latest`. Releases from before the image existed have no image. To build the image from a clone instead, run `docker build -t ghcr.io/motoki317/noctiluca .` in the clone.

The image runs noctiluca as the user `noctiluca`, with UID 1000 and GID 1000, in the home and working directory `/home/noctiluca`.

### Add the model CLI

The base image has no model CLI. To add one, build your own image on top of `ghcr.io/motoki317/noctiluca`. This `Dockerfile` adds Claude Code with its official installer:

```dockerfile
FROM ghcr.io/motoki317/noctiluca
USER root
RUN apt-get update \
    && apt-get install -y --no-install-recommends curl \
    && rm -rf /var/lib/apt/lists/*
# The installer writes to the home directory of root. Copy the CLI to a directory that user noctiluca can run.
RUN curl -fsSL https://claude.ai/install.sh | bash \
    && cp -L /root/.local/bin/claude /usr/local/bin/claude \
    && rm -rf /root/.local /root/.claude
USER noctiluca
```

For FreeHand, replace the last comment and `RUN` with these lines:

```dockerfile
# The installer writes to the home directory of root. Put FreeHand and its Python where user noctiluca can run them.
ENV UV_TOOL_DIR=/opt/uv/tools UV_TOOL_BIN_DIR=/usr/local/bin UV_PYTHON_INSTALL_DIR=/opt/uv/python
RUN curl -LsSf https://raw.githubusercontent.com/microsoft/FreeHand/main/install.sh | sh
```

Build the image. The examples below call it `my-noctiluca`:

```sh
docker build -t my-noctiluca .
```

If you installed Claude Code with its native installer on a Linux host with the same CPU architecture, you can use that binary instead of building an image. Copy it into `.local/bin/claude` inside the host directory that you will mount as `/home/noctiluca` (such as `~/noctiluca` in the next step), because the container's `PATH` starts with `/home/noctiluca/.local/bin`:

```sh
mkdir -p ~/noctiluca/.local/bin
cp "$(readlink -f "$(command -v claude)")" ~/noctiluca/.local/bin/claude
```

Then use `ghcr.io/motoki317/noctiluca` where the examples below say `my-noctiluca`. To update the CLI, copy the binary again.

### Prepare the home directory

Create a host directory, such as `~/noctiluca`, to mount as `/home/noctiluca`. UID 1000 must own it and the files in it. If your UID is not 1000, run `sudo chown -R 1000:1000 ~/noctiluca` after you put the files in place. Mounting this directory preserves the config, the database, the memory directory, the model's working directory, and the model CLI login when you replace the container.

Put `config.yaml` from step 4 in this host directory. noctiluca reads `config.yaml` from its working directory, `/home/noctiluca`, so relative paths in the config resolve against `/home/noctiluca`.

For each token in `config.yaml`, choose one of these:

- `{file: path}`: place a file of mode 0600 in this host directory.
- `{env: NAME}`: create an environment file of mode 0600 on the host (such as `~/noctiluca.env`) with a `NAME=value` line for each token, and pass it with `--env-file` when you start the container.

Log in to the model CLI once. The model CLI stores its login in `/home/noctiluca` on the mounted directory.

For Claude Code:

```sh
docker run --rm -it -v ~/noctiluca:/home/noctiluca my-noctiluca claude auth login
```

Claude Code prints a URL. Open it in a browser. If Claude Code asks for a code, paste the code that the browser shows.

For FreeHand with a ChatGPT sign-in, run the login with `--network host` and open the printed link in a browser on the host. After sign-in, the browser returns to `127.0.0.1:1455` in the container, so the container needs `--network host` for the host browser to reach that address (see **MCP login** under [Limits](#limits)):

```sh
docker run --rm -it --network host -v ~/noctiluca:/home/noctiluca my-noctiluca freehand login --no-browser
```

### Run

Start the container in the background and follow its log:

```sh
docker run -d --name noctiluca --init --restart unless-stopped -e TZ=Asia/Tokyo \
  -v ~/noctiluca:/home/noctiluca --env-file ~/noctiluca.env my-noctiluca
docker logs -f noctiluca
```

- `-e TZ=` sets the time zone of the container, which is UTC without it. noctiluca shows the agent the time of each input in this zone. Use your own zone in place of `Asia/Tokyo`.
- Omit `--env-file ~/noctiluca.env` if every token comes from a file.
- `--init` runs an init process that reaps exited processes. Without `--init`, noctiluca runs as PID 1, and each process that the agent's commands leave behind stays as a zombie.
- `--restart unless-stopped` restarts the container when it exits and when the Docker daemon starts, unless you stopped it manually with `docker stop noctiluca`.

After you edit `config.yaml` or `owner/`, run `docker restart noctiluca`.

To upgrade noctiluca and the model CLI, rebuild your image from the newest base image without cache, remove the old container, and run the `docker run -d` command again:

```sh
docker build --pull --no-cache -t my-noctiluca .
docker stop noctiluca && docker rm noctiluca
```

If you copied the CLI from the host, run `docker pull ghcr.io/motoki317/noctiluca` in place of `docker build` (and copy the `claude` binary again if you updated it on the host).

### Limits

- **Tools.** The agent can use only the commands in the image: noctiluca, Git, the model CLI, and the base commands of Debian, such as bash. Install every other tool that the agent needs in your own image, such as `gh` or `jq`. A memory backup over SSH needs `openssh-client` in the image and a key in `~/.ssh` inside `/home/noctiluca` (on the host, `~/noctiluca/.ssh`).
- **Events.** `events.listen` must be `127.0.0.1:<port>` ([Events](events.md)), which is the container's loopback address. `-p` cannot publish it. To let senders reach `127.0.0.1:<port>`, run each sender inside the container, or add `--network host` when you start the `noctiluca` container so programs on the host can reach it.
- **MCP login.** `noctiluca mcp-login` waits for the redirect from the browser at `127.0.0.1` on a random port. To let a browser on the host reach that port, run the command with `--network host`, and restart the `noctiluca` container afterward:

  ```sh
  docker run --rm -it --network host -v ~/noctiluca:/home/noctiluca my-noctiluca noctiluca mcp-login <name>
  docker restart noctiluca
  ```

  If the config reads the `client_secret` of the server with `{env: NAME}`, also pass `--env-file` to `mcp-login`.

`--network host` works on Docker Engine on Linux. Docker Desktop 4.34 and newer supports it after you sign in to a Docker account and turn on **Enable host networking** under **Settings** > **Resources** > **Network**. It does not work with Enhanced Container Isolation ([Docker's guide](https://docs.docker.com/engine/network/drivers/host/)).
