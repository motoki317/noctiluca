# Discord

## Create the bot

1. In the [Discord Developer Portal](https://discord.com/developers/applications), create an application with a bot, and save its token in `~/.config/noctiluca/discord-bot-token`.
2. Turn on the **Message Content** intent. Also turn on **Server Members** if `trust.groups` lists roles.
3. Turn off **Public Bot**, so others cannot add the bot to their servers.
4. Invite the bot with the `bot` scope and these permissions: View Channels, Send Messages, Send Messages in Threads, Create Public Threads, Read Message History, Add Reactions, Attach Files, and Embed Links.
5. Grant View Channels only in the channels where the bot works. A message in any channel that the bot can see can start a turn.

## Config

```yaml
messaging:
  - name: discord
    type: discord
    owner: "123456789012345678"  # your Discord user ID
    discord:
      token:
        file: discord-bot-token
    trust: {}
```

[Chat platforms](index.md) explains the keys that every platform shares.

| Key | Description |
|---|---|
| `token` | **Required.** Bot token. |

### Let others in

To let others start turns, replace `trust: {}` in the entry. The example below trusts one person and one role, and requires a mention in channels without an override. It ignores a noisy channel, allows one channel without a mention, and lets only the owner and the alert bot start turns in the alert channel:

```yaml
    trust:
      users:
        - "234567890123456789"
      groups:
        - "345678901234567890"
    require_mention: true
    overrides:
      - id: "456789012345678901"
        ignore: true
      - id: "567890123456789012"
        require_mention: false
      - id: "678901234567890123"
        require_mention: false
        trust:
          bots:
            - "789012345678901234"
```

## IDs

Users, bots, roles (for `trust.groups`), and channels have numeric IDs. Quote them in the config. To copy one, turn on **Developer Mode** in Discord's **Advanced** settings, then right-click the user, role, or channel and copy its ID.

## One running entry per token

Use each bot token in only one entry of one running noctiluca instance. Discord sends each event to every connection of a token, so a second connection answers every message again.
