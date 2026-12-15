# Quickstart

Run noctiluca as a Slack bot that drives Claude Code, with every other setting at its default. You need a Claude subscription and a Slack workspace where you can install an app. Pick **Binary** (needs Git) or **Docker** (needs Docker) in each step.

## 1. Install noctiluca and Claude Code

::: code-group

```sh [Binary]
mkdir -p ~/.local/bin ~/.config/noctiluca
# Replace linux_amd64 with linux_arm64 or darwin_arm64 if needed.
curl -fsSL https://github.com/motoki317/noctiluca/releases/latest/download/noctiluca_linux_amd64.tar.gz | tar -xz -C ~/.local/bin noctiluca

# Skip these if you already use Claude Code 2.1.316 or newer.
curl -fsSL https://claude.ai/install.sh | bash
claude auth login
```

```sh [Docker]
mkdir -p ~/.config/noctiluca
# If `id -u` is not 1000: sudo chown -R 1000:1000 ~/.config/noctiluca
docker run --rm -it -v ~/.config/noctiluca:/home/noctiluca ghcr.io/motoki317/noctiluca \
  bash -c 'curl -fsSL https://claude.ai/install.sh | bash && claude auth login'
```

:::

`claude auth login` prints a URL. Open it in a browser, and paste the code back if Claude Code asks for one. Both variants keep noctiluca's config, tokens, database, and memory in `~/.config/noctiluca`. The Docker container mounts `~/.config/noctiluca` as its home directory, so Claude Code and its login stay there too.

::: details Build from source instead
```sh
nix build                                   # Linux only. Writes ./result/bin/noctiluca
go build -o bin/noctiluca ./cmd/noctiluca   # Go 1.26.10 or newer
```
:::

## 2. Create the Slack app

1. Open [Create New App](https://api.slack.com/apps?new_app=1), choose **From a manifest**, paste the contents of [contrib/slack-app-manifest.yaml](https://github.com/motoki317/noctiluca/blob/main/contrib/slack-app-manifest.yaml), and install the app to your workspace.
2. Save the two tokens. **OAuth & Permissions** shows the Bot User OAuth Token (`xoxb-…`). Under **Basic Information**, generate an app-level token (`xapp-…`) with the `connections:write` scope.

   ```sh
   cd ~/.config/noctiluca
   (umask 077; read -rp 'xapp- token: ' t && echo "$t" > slack-app-token)
   (umask 077; read -rp 'xoxb- token: ' t && echo "$t" > slack-bot-token)
   ```

3. Copy your member ID: in Slack, open your profile, then **⋮** (More), then **Copy member ID**.

## 3. Write the config

Save this as `~/.config/noctiluca/config.yaml`, and replace `U_OWNER_ID` with your member ID:

<<< @/../config.example.yaml

`trust: {}` lets only you start turns. Every turn can run shell commands, so read [Trust](design.md#trust) before you let others in.

## 4. Run

::: code-group

```sh [Binary]
noctiluca --config ~/.config/noctiluca/config.yaml run
```

```sh [Docker]
# If `id -u` is not 1000, run the chown from step 1 again first.
# --init reaps the processes that the agent's commands leave behind.
docker run --rm -it --init -v ~/.config/noctiluca:/home/noctiluca ghcr.io/motoki317/noctiluca
```

:::

Send the bot a DM in Slack.

## What is running

- noctiluca connects to Slack over Socket Mode and starts `claude` as its child process. One Claude Code session handles every message.
- noctiluca stores each incoming message in `noctiluca.db` before the model sees it. The agent replies only by calling a send tool.
- On the first run, noctiluca creates `noctiluca.db`, the agent's `memory/` Git repository, and the model's `work/` directory next to the config.
- noctiluca logs to the terminal. Ctrl-C (or SIGTERM) stops noctiluca, the model CLI, and the commands that the agent started.

[Design](design.md) explains why noctiluca works this way.

## Next

- [Run as a service](service/) so that noctiluca survives logouts and reboots.
- Tell the agent who it is and who you are in [Memory](memory.md#tell-the-agent-who-it-is-and-who-you-are).
- [Configuration](configuration.md) lists every key and the page that explains it.
