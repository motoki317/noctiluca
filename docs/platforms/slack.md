# Slack

## Create the app

Follow the [Quickstart](../quickstart.md#_2-create-the-slack-app) to create the app from [contrib/slack-app-manifest.yaml](https://github.com/motoki317/noctiluca/blob/main/contrib/slack-app-manifest.yaml) and save its two tokens. The manifest creates a Slack app for one `messaging` entry.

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

[Chat platforms](index.md) explains the keys that every platform shares.

| Key | Description |
|---|---|
| `app_token` | **Required.** App-level token (`xapp-…`) with the `connections:write` scope. |
| `bot_token` | **Required.** Bot User OAuth Token (`xoxb-…`). All posts use this token. |
| `user_token` | A user token (`xoxp-…`). With it, the agent can read the public channels that the token's user joined and search the workspace. It needs the user scopes that are commented out in the manifest. |

### Let others in

To let others start turns, replace `trust: {}` in the entry. The example below trusts one person and one user group, and requires a mention in channels without an override. It ignores a noisy channel, allows one channel without a mention, and lets only the owner and the alert bot start turns in the alert channel:

```yaml
    trust:
      users:
        - U0123FRIEND
      groups:
        - S0123TEAM
    require_mention: true
    overrides:
      - id: C0123NOISY
        ignore: true
      - id: C0123TEAM
        require_mention: false
      - id: C0123ALERTS
        require_mention: false
        trust:
          bots:
            - U0123ALERTBOT
```

With `require_mention: true`, a click on choice buttons that the bot posted also starts a turn.

## IDs

- User: the member ID (`U…`). In Slack, open the profile, then **⋮** (More), then **Copy member ID**.
- Channel: `C…`, `D…` (DM), or `G…`.
- User group: `S…`. noctiluca reads its members again every hour.
- Bot: a Slack post without a user ID, such as an incoming webhook post, carries only its bot ID (`B…`). If you are unsure which ID a bot sends, list both the bot's user ID and its bot ID in `trust.bots`.
- A post that a person makes through an app with their own user token carries both their user ID and a bot ID. noctiluca treats it as a bot post from that user ID, even for the owner. To trust those posts, list the user ID in `trust.bots`.
