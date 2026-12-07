# Running noctiluca

Anyone who can message the agent can make it run shell commands as your Unix user. Read [Trust](design.md#trust) before connecting noctiluca to a shared workspace.

## 1. Install

For prebuilt release archives, see the [README quick start](../README.md#quick-start). To build the binary from source:

```sh
nix build            # Linux only. Writes ./result/bin/noctiluca
# or, with Go 1.26.10 or newer:
go build -o bin/noctiluca ./cmd/noctiluca
```

To run noctiluca in a container instead, see [Docker](docker.md).

## 2. Install Git and a model CLI

noctiluca requires Git and one model CLI:

- Claude Code CLI 2.1.316 or newer, logged in with a Claude subscription.
- FreeHand 0.1.2 or newer, logged in with `freehand login`.

**Claude Code.** Claude Code uses `~/.claude` by default and shares your login, settings, and history. Set `CLAUDE_CONFIG_DIR` in noctiluca's environment to give it its own home. The agent gets external MCP servers only from `mcp_servers` in noctiluca's config.

**FreeHand.** Give each instance its own `FREEHAND_HOME`, using the same absolute path for `freehand login` and noctiluca's environment. Each time noctiluca opens a session, it rewrites the `noctiluca` MCP entry in `$FREEHAND_HOME/config.json` with the current tool hub URL, so two instances sharing a home overwrite each other and your own FreeHand sessions in that home see a server that answers HTTP 401. FreeHand also gives the agent every other MCP server in that file. Keep `NOCTILUCA_HUB_BEARER` in the shell environment if you customize `shell_environment_policy`.

With a ChatGPT sign-in, FreeHand uses your plan under Section 3.1 of the [Sign in with ChatGPT Terms](https://openai.com/policies/sign-in-with-chatgpt-terms/), which states “Another user’s activity must not trigger requests to the authenticated user’s account.” and forbids “Using one user’s subscription to fulfill another user’s requests.” noctiluca does not enforce these terms. `trust` controls who can start turns.

## 3. Create a chat bot

Each platform gives you tokens to put in the config in step 4.

**Slack.** Follow step 2 of the [README quick start](../README.md#quick-start).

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

## 4. Configure

Copy [config.example.yaml](../config.example.yaml) to `config.yaml` and edit it. Its comments document every key.

- Relative paths in the config resolve against the config file, not the current directory.
- Write each token as `{env: NAME}` (read from environment variable `NAME`) or `{file: path}` (read from that file, with no environment variable needed).
- Environment variables prefixed with `NOCTILUCA_` override config keys (for example, `NOCTILUCA_LOG_LEVEL` sets `log.level`).

## 5. Run

```sh
noctiluca --config config.yaml run
```

noctiluca runs in the foreground and logs to stderr. Ctrl-C or SIGTERM stops noctiluca, the model CLI, and the commands that it started.

The shell or service manager starting noctiluca must put Git and the model CLI on `PATH` (or set `model.executable` to the model CLI's path) and provide every `{env: NAME}` token.

### systemd user service (Linux)

Put these files in place:

| What | Where |
|---|---|
| the binary | `~/.local/bin/noctiluca` |
| `config.yaml` | `~/.config/noctiluca/config.yaml` |
| [contrib/noctiluca.service](../contrib/noctiluca.service) | `~/.config/systemd/user/noctiluca.service` |
| environment file (mode 0600) with `NAME=value` for each `{env: NAME}` token | `~/.config/noctiluca/environment` |

With the default paths from `config.example.yaml`, the database, memory directory, and model working directory also land in `~/.config/noctiluca/`.

A user unit does not read your login shell's `PATH`. Add any missing directory for Git or the model CLI to the `PATH` line in the unit.

Reload systemd, enable and start the service, and follow its log:

```sh
systemctl --user daemon-reload
systemctl --user enable --now noctiluca.service
journalctl --user -u noctiluca.service -f
```

### launchd agent (macOS)

Put these files in place:

| What | Where |
|---|---|
| the binary | `~/.local/bin/noctiluca` |
| `config.yaml` | `~/.config/noctiluca/config.yaml` |
| [contrib/noctiluca.plist](../contrib/noctiluca.plist), replacing each `/Users/you` with your home directory path | `~/Library/LaunchAgents/noctiluca.plist` |

launchd has no environment file. Write each token in the config as `{file: path}` with mode 0600 (for example, `{file: slack-bot-token}` reads `~/.config/noctiluca/slack-bot-token`).

launchd does not read your login shell's `PATH`. Add any missing directory for Git or the model CLI to the `PATH` in the plist.

Load and start the agent, then follow its log:

```sh
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/noctiluca.plist
tail -f ~/Library/Logs/noctiluca.log
```

To restart noctiluca, run `launchctl kickstart -k gui/$(id -u)/noctiluca`.

If noctiluca crashes under launchd, the model CLI and the commands it started can keep running, because noctiluca starts each in its own process group and launchd cleans up only noctiluca's group.

## 6. Set up memory

The memory directory (`memory.dir`) is a Git repository that noctiluca creates on the first run.

- **Your files.** Write who the agent is and who you are in `owner/` (for example `owner/soul.md` and `owner/user.md`). Every file in `owner/` loads into the system prompt, and edits take effect after you restart noctiluca. noctiluca tells the agent to leave `owner/` alone, and the agent owns every other file.
- **Backup.** Add a private Git remote that the Unix user of noctiluca can push to without a prompt: in `memory.dir`, run `git remote add origin <url>` and `git push -u origin HEAD`. The agent pushes after each commit. When the remote rejects a push, the agent overwrites the remote with its local history (`git push --force-with-lease`), dropping commits pushed from elsewhere. Edit and commit `owner/` directly in `memory.dir`, not in another clone or a web editor.
- **Your own steps.** The heartbeat makes the agent check its open work every `heartbeat.interval` (1h by default). To add steps to the heartbeat or nightly rest, write them in `procedures/heartbeat.md` or `procedures/rest.md` in `memory.dir`. Name a section of the shipped procedure ([heartbeat.md](../pkg/usecase/memory/heartbeat.md), [rest.md](../pkg/usecase/memory/rest.md)), or quote the sentence that your step replaces.

## 7. Register an OAuth client for an MCP server

`noctiluca mcp-login <name>` logs in to one `mcp_servers` entry ([config.example.yaml](../config.example.yaml)). By default, it registers noctiluca dynamically with the authorization server. A server that forbids dynamic registration requires a client that you register yourself and set in `mcp_servers` with `client_id`, `client_secret`, and `authorization_server`.

Register the client as a desktop or native app with no redirect URI. `mcp-login` receives the redirect at `http://127.0.0.1:<random port>/callback`, and only a desktop or native client accepts any loopback port. Open the login URL in a browser that can reach that address (typically on the same machine).

**Google Workspace.** Google's MCP servers require a client that you register ([Google's guide](https://developers.google.com/workspace/guides/configure-mcp-servers)):

- Create a Desktop app client with **Use this client for an AI-powered agent** selected. For personal accounts, the guide's Quick setup for personal use creates this client and enables the APIs and MCP services on one page (verify that the option is selected). Quick setup logins do not expire after 7 days, unlike External apps in Testing status. In a Google Workspace organization, an administrator might still need to allow restricted scopes, such as those of Gmail.
- Set `authorization_server: https://accounts.google.com`.
- Set `scopes`. Without `scopes`, `mcp-login` requests every scope the server lists. For Gmail, that includes sending mail and full mailbox access (`https://mail.google.com/`).
- Use the `/mcp/v1` URLs from Google's guide, such as `https://gmailmcp.googleapis.com/mcp/v1`. Gmail asks you to approve reads of mail that Google marks as external, such as a GitHub notification. noctiluca passes the request to the model, which asks you in chat and retries the tool call once you allow it. Google, not noctiluca, keeps **Always allow this tool**, so later calls with the same login might read external mail without asking, including from other programs. noctiluca tells the model to leave each answer to you, but the model can answer by itself ([Trust](design.md#trust)).
- Google's guide requires membership in the [Google Workspace Developer Preview Program](https://developers.google.com/workspace/preview). Without it, Google might reject each tool call with this error: `Access to this tool requires that your Google Cloud project (<number>) is enrolled in the Google Workspace Developer Preview Program`.
