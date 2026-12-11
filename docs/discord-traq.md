# Discord and traQ

Follow the [Quickstart](quickstart.md), but create the bot below instead of the Slack app, and use one of these `messaging` entries ([reference](configuration.md#messaging)).

Use each bot token in only one `messaging` entry of one running noctiluca instance. Both platforms send each event to every connection of a token, so a second connection answers every message again.

## Discord

Create an application with a bot and keep its token:

- Enable the Message Content intent. Also enable the Server Members intent if you list Discord roles in `trust.groups`.
- Disable Public Bot so that others cannot add the bot to their servers.
- Invite the bot with the `bot` scope and these permissions: View Channels, Send Messages, Send Messages in Threads, Create Public Threads, Read Message History, Add Reactions, Attach Files, and Embed Links.
- After inviting the bot, allow View Channels only in the channels where it works, because a message in any channel it can see can start a turn.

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

## traQ

Create a bot in WebSocket mode, keep its access token, and subscribe it to these events:

```
MESSAGE_CREATED  MENTION_MESSAGE_CREATED  MESSAGE_UPDATED  MESSAGE_DELETED
DIRECT_MESSAGE_CREATED  DIRECT_MESSAGE_UPDATED  DIRECT_MESSAGE_DELETED
BOT_MESSAGE_STAMPS_UPDATED
```

```yaml
messaging:
  - name: traq
    type: traq
    owner: 01234567-89ab-cdef-0123-456789abcdef  # your traQ user UUID
    traq:
      origin: https://q.example.com
      access_token:
        file: traq-bot-token
    trust: {}
```
