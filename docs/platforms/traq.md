# traQ

## Create the bot

Create a bot in WebSocket mode, subscribe it to these events, and save its access token in `~/.config/noctiluca/traq-bot-token`:

```
MESSAGE_CREATED  MENTION_MESSAGE_CREATED  MESSAGE_UPDATED  MESSAGE_DELETED
DIRECT_MESSAGE_CREATED  DIRECT_MESSAGE_UPDATED  DIRECT_MESSAGE_DELETED
BOT_MESSAGE_STAMPS_UPDATED
```

## Config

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

| Key | Description |
|---|---|
| `origin` | **Required.** The traQ origin, such as `https://q.example.com`, with no path. |
| `access_token` | **Required.** Bot access token. |

## IDs

Users, groups (for `trust.groups`), and channels have UUIDs. Write every ID in the entry in lowercase.
