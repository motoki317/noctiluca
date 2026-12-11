# Discord and traQ

Follow the [Quickstart](quickstart.md), but create the bot below instead of the Slack app, and replace the `messaging` entry in the config. [Chat platform reference](reference/platforms.md) lists what each bot needs.

## Discord

1. Create an application with a bot, and keep its token in `~/.config/noctiluca/discord-bot-token`.
2. Turn on the [intents](reference/platforms.md#discord-intents) and turn off [Public Bot](reference/platforms.md#public-bot).
3. Invite the bot with the [permissions](reference/platforms.md#discord-permissions), then [limit the channels it can see](reference/platforms.md#discord-channel-visibility).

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

Create a bot in WebSocket mode, subscribe it to the [events](reference/platforms.md#traq-events), and keep its access token in `~/.config/noctiluca/traq-bot-token`.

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
