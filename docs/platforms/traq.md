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

[Chat platforms](index.md) explains the keys that every platform shares.

| Key | Description |
|---|---|
| `origin` | **Required.** The traQ origin, such as `https://q.example.com`, with no path. |
| `access_token` | **Required.** Bot access token. |

### Let others in

To let others start turns, replace `trust: {}` in the entry. The example below trusts one person and one group, and requires a mention in channels without an override. It ignores a noisy channel, allows one channel without a mention, and lets only the owner and the alert bot start turns in the alert channel:

```yaml
    trust:
      users:
        - aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa
      groups:
        - bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb
    require_mention: true
    overrides:
      - id: cccccccc-cccc-4ccc-8ccc-cccccccccccc
        ignore: true
      - id: dddddddd-dddd-4ddd-8ddd-dddddddddddd
        require_mention: false
      - id: eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee
        require_mention: false
        trust:
          bots:
            - ffffffff-ffff-4fff-8fff-ffffffffffff
```

## IDs

Users, bots, groups (for `trust.groups`), and channels have UUIDs. Write every ID in the entry in lowercase. For a bot, use its user UUID.

## One running entry per token

Use each bot token in only one entry of one running noctiluca instance. traQ sends each event to every connection of a token, so a second connection answers every message again.
