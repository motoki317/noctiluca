# Quickstart

This page sets up noctiluca as a Slack bot that drives Claude Code. For another [chat platform](platforms/) or [model CLI](models/), use the setup and config on that page.

You must have a Claude subscription and a Slack workspace where you can install an app. In each step, choose **Binary** (requires Git and `~/.local/bin` on your `PATH`) or **Docker**.

## 1. Install noctiluca and Claude Code

::: code-group

```sh [Binary]
mkdir -p ~/.local/bin ~/.config/noctiluca
# Or linux_arm64, darwin_arm64
curl -fsSL https://github.com/motoki317/noctiluca/releases/latest/download/noctiluca_linux_amd64.tar.gz \
  | tar -xz -C ~/.local/bin noctiluca

# Skip these if you already use Claude Code 2.1.316 or newer.
curl -fsSL https://claude.ai/install.sh | bash
claude auth login
```

```sh [Docker]
mkdir -p ~/.config/noctiluca
# If `id -u` is not 1000, run this, and use sudo for steps 2 and 3:
# sudo chown -R 1000:1000 ~/.config/noctiluca
docker run --rm -it -v ~/.config/noctiluca:/home/noctiluca \
  ghcr.io/motoki317/noctiluca bash -c \
  'curl -fsSL https://claude.ai/install.sh | bash && claude auth login'
```

:::

`claude auth login` prints a URL. Open it in a browser. If Claude Code asks for a code, paste it into the terminal.

::: details Build from source instead
```sh
nix build  # Linux only. Writes ./result/bin/noctiluca
go build -o bin/noctiluca ./cmd/noctiluca  # Go 1.26.10 or newer
```
:::

## 2. Create the Slack app

1. [Create an app](https://api.slack.com/apps?new_app=1) **From a manifest** with [contrib/slack-app-manifest.yaml](https://github.com/motoki317/noctiluca/blob/main/contrib/slack-app-manifest.yaml), and install it to your workspace.
2. Under **Basic Information**, create an app-level token (`xapp-…`) with the `connections:write` scope. Under **OAuth & Permissions**, copy the bot token (`xoxb-…`).
3. Save both tokens in `~/.config/noctiluca`. After each `cat` command, paste the token, then press Enter and Ctrl-D:

   ```sh
   cd ~/.config/noctiluca
   (umask 077; cat > slack-app-token)
   (umask 077; cat > slack-bot-token)
   ```

## 3. Write the config

Save the following file as `~/.config/noctiluca/config.yaml`. Replace `U_OWNER_ID` with your Slack member ID. To copy it, open your profile in Slack and select **⋮** > **Copy member ID**.

<<< @/../config.example.yaml

## 4. Run

::: code-group

```sh [Binary]
noctiluca --config ~/.config/noctiluca/config.yaml run
```

```sh [Docker]
# If `id -u` is not 1000, run the chown from step 1 again first
docker run --rm -it -v ~/.config/noctiluca:/home/noctiluca \
  ghcr.io/motoki317/noctiluca
```

:::

To verify the setup, send the bot a DM in Slack. If it does not reply, read the log in the terminal. Ctrl-C stops noctiluca and everything that the agent started.

## Next

- Keep noctiluca running [as a service](service/).
- [Tell the agent who it is and who you are](memory.md#tell-the-agent-who-it-is-and-who-you-are).
- Change other settings in [Configuration](configuration.md).
- Read [Trust](design.md#trust) before you let others start turns.
