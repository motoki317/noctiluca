# Slack

## Create the app

The [Quickstart](../quickstart.md#_2-create-the-slack-app) creates the app from [contrib/slack-app-manifest.yaml](https://github.com/motoki317/noctiluca/blob/main/contrib/slack-app-manifest.yaml) and saves its two tokens. The manifest creates a Slack app for one `messaging` entry.

To use an app that you created earlier, turn on **Agents** and **Interactivity & Shortcuts** in [your app settings](https://api.slack.com/apps), then reinstall the app in your workspace.

## Config

```yaml
messaging:
  - name: slack
    type: slack
    owner: U0123ABCD
    slack:
      app_token:
        file: slack-app-token
      bot_token:
        file: slack-bot-token
    trust: {}
```

| Key | Description |
|---|---|
| `app_token` | **Required.** App-level token (`xapp-…`) with the `connections:write` scope. |
| `bot_token` | **Required.** Bot User OAuth Token (`xoxb-…`). All posts use this token. |
| `user_token` | A user token (`xoxp-…`). With it, the agent can read the public channels that the token's user joined and search the workspace. It needs the user scopes that are commented out in the manifest. |
| `group_refresh_interval` | How often noctiluca refreshes the members of the Slack user groups in `trust.groups`. Default `1h`. |

## IDs

- User: the member ID (`U…`). In Slack, open the profile, then **⋮** (More), then **Copy member ID**.
- Channel: `C…`, `D…` (DM), or `G…`.
- User group: `S…`.
- Bot: a Slack post without a user ID, such as an incoming webhook post, carries only its bot ID (`B…`). If unsure, list both the bot's user ID and its bot ID in `trust.bots`.
- A post that a person makes through an app with their own user token carries their user ID and a bot ID. noctiluca treats it as a bot post from that user ID, even for the owner, so list the user ID in `trust.bots` to trust such posts.
