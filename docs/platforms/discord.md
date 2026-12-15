# Discord

## Create the bot

1. In the [Discord Developer Portal](https://discord.com/developers/applications), create an application with a bot, and save its token in `~/.config/noctiluca/discord-bot-token`.
2. Turn on the **Message Content** intent. Also turn on **Server Members** if `trust.groups` lists roles.
3. Turn off **Public Bot**, so that others cannot add the bot to their servers.
4. Invite the bot with the `bot` scope and these permissions: View Channels, Send Messages, Send Messages in Threads, Create Public Threads, Read Message History, Add Reactions, Attach Files, and Embed Links.
5. Grant View Channels only in the channels where the bot works, because a message in any channel that the bot can see can start a turn.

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

| Key | Description |
|---|---|
| `token` | **Required.** Bot token. |

## IDs

Users, roles (for `trust.groups`), and channels have numeric IDs.
