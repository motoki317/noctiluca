# Quickstart

Run noctiluca as a Slack bot with Claude Code. You need a Claude subscription and a Slack workspace where you can install an app. For another [chat platform](platforms/) or [model CLI](models/), use the setup and config on that page.

## 1. Create the Slack app

1. [Create an app](https://api.slack.com/apps?new_app=1) **From a manifest** with [contrib/slack-app-manifest.yaml](https://github.com/motoki317/noctiluca/blob/main/contrib/slack-app-manifest.yaml), and install it to your workspace.
2. Under **Basic Information**, create an app-level token (`xapp-…`) with the `connections:write` scope. Under **OAuth & Permissions**, copy the bot token (`xoxb-…`).

## 2. Write the config

```sh
mkdir -p ~/.config/noctiluca
cd ~/.config/noctiluca
```

Save this as `config.yaml`. Replace `U_OWNER_ID` with your Slack member ID (your profile > **⋮** > **Copy member ID**).

<<< @/../config.example.yaml

## 3. Set the tokens

```sh
touch environment && chmod 600 environment
```

Put the Slack tokens in `environment`:

```ini
SLACK_APP_TOKEN=xapp-…
SLACK_BOT_TOKEN=xoxb-…
```

Install Claude Code and sign in with the URL that it prints:

::: code-group

```sh [Docker]
docker run --rm -it --user "$(id -u):$(id -g)" -e HOME=/home/noctiluca \
  -v ~/.config/noctiluca:/home/noctiluca \
  ghcr.io/motoki317/noctiluca bash -c 'noctiluca install && claude setup-token'
# Add the token to environment as CLAUDE_CODE_OAUTH_TOKEN=<token>
```

```sh [Binary]
# Requires Git, Bash, curl and ~/.local/bin on PATH
mkdir -p ~/.local/bin
# Or linux_arm64, darwin_arm64
curl -fsSL https://github.com/motoki317/noctiluca/releases/latest/download/noctiluca_linux_amd64.tar.gz \
  | tar -xz -C ~/.local/bin noctiluca
noctiluca install && claude auth login
```

:::

## 4. Run

::: code-group

```sh [Docker]
docker run --rm --user "$(id -u):$(id -g)" -e HOME=/home/noctiluca \
  -v ~/.config/noctiluca:/home/noctiluca --env-file environment \
  ghcr.io/motoki317/noctiluca
```

```sh [Binary]
(set -ae; . ./environment; exec noctiluca run)
```

:::

Send the bot a DM in Slack. If it does not reply, read the log in the terminal. Ctrl-C stops noctiluca and everything that the agent started.

::: details Build from a source checkout instead
```sh
nix build  # Writes ./result/bin/noctiluca
go build -o bin/noctiluca ./cmd/noctiluca  # Go 1.26.12 or newer
```
:::

## Next

- Keep noctiluca running [as a service](service/).
- [Tell the agent who it is and who you are](memory.md#tell-the-agent-who-it-is-and-who-you-are).
- Change other settings in [Configuration](configuration.md).
- Read [Trust](design.md#trust) before you let others start turns.
