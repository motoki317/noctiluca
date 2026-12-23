# Slack

One `messaging` entry connects one Slack app and decides who can start turns with it.

## Create the app

1. [Create an app](https://api.slack.com/apps?new_app=1) **From a manifest** with [contrib/slack-app-manifest.yaml](https://github.com/motoki317/noctiluca/blob/main/contrib/slack-app-manifest.yaml), and install it to your workspace.
2. Under **Basic Information**, create an app-level token (`xapp-…`) with the `connections:write` scope. Under **OAuth & Permissions**, copy the bot token (`xoxb-…`).
3. Save both next to the config file. After each `cat` command, paste the token, then press Enter and Ctrl-D:

   ```sh
   cd ~/.config/noctiluca
   (umask 077; cat > slack-app-token)
   (umask 077; cat > slack-bot-token)
   ```

## Config

Only `name`, `type`, `owner`, `app_token`, and `bot_token` are required. For a bot that only you can use, set `trust: {}`.

```yaml
messaging:
  - name: slack
    type: slack
    owner: U0123ABCD  # you: Slack profile > ⋮ > Copy member ID
    slack:
      app_token:
        file: slack-app-token  # next to this config, or env: NAME
      bot_token:
        file: slack-bot-token
      # Optional. Lets the agent search the workspace and read the
      # public channels that the token's user joined. Needs the user
      # scopes in the manifest's comments.
      # user_token:
      #   file: slack-user-token
    trust:  # who else can start turns. Without it, anyone can
      users:
        - U0123FRIEND
      groups:
        - S0123TEAM  # user group, read again every hour
    require_mention: true  # default false: no mention needed
    # Per channel or DM, with its threads. ID: channel name > About
    overrides:
      - id: C0123NOISY
        ignore: true  # ignores you too
      - id: C0123TEAM
        require_mention: false
      - id: C0123ALERTS
        require_mention: false
        trust:  # replaces the whole trust above
          bots:
            - U0123ALERTBOT  # alert bot
```

## Who can start turns {#trust}

- `trust: {}` lets only you start turns. **Without `trust`, anyone who can reach the bot can start turns**, including other bots. Read [Trust](../design.md#trust) before you let others in.
- If people you do not trust can make a bot post, list that bot only in an override, like the alert bot above.
- Posts without a user ID, such as incoming webhook posts, need the bot ID (`B…`) in `bots`. If you are unsure which ID a bot uses, list both its user ID and its bot ID (`B…`).
- A post made through an app with a user token counts as a bot post, even with your own user token. To trust such posts, list that person's member ID in `bots`.

## What starts a turn without a mention {#require-mention}

With `require_mention: true`, these still start turns:

- DMs
- posts in a thread where the bot posted, or whose first message it reacted to
- reactions to the bot's posts, and clicks on its choice buttons
