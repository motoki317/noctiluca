# traQ

One `messaging` entry connects one traQ bot and decides who can start turns with it.

## Create the bot

1. Create a bot in WebSocket mode, and subscribe it to these events:

   ```
   MESSAGE_CREATED  MENTION_MESSAGE_CREATED
   MESSAGE_UPDATED  MESSAGE_DELETED
   DIRECT_MESSAGE_CREATED
   DIRECT_MESSAGE_UPDATED  DIRECT_MESSAGE_DELETED
   BOT_MESSAGE_STAMPS_UPDATED
   ```

2. Save its access token next to the config file. After the `cat` command, paste the token, then press Enter and Ctrl-D:

   ```sh
   cd ~/.config/noctiluca
   (umask 077; cat > traq-bot-token)
   ```

## Config

Only `name`, `type`, `owner`, `origin`, and `access_token` are required. For a bot that only you can use, set `trust: {}`. Every ID must be a lowercase UUID.

```yaml
messaging:
  - name: traq
    type: traq
    owner: 01234567-89ab-cdef-0123-456789abcdef  # your user UUID
    traq:
      origin: https://q.example.com  # no path
      access_token:
        file: traq-bot-token  # next to this config, or env: NAME
    trust:  # who else can start turns. Without it, anyone can
      users:
        - aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa
      groups:  # read again every hour
        - bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb
    require_mention: true  # default false: no mention needed
    overrides:  # per channel or DM channel
      - id: cccccccc-cccc-4ccc-8ccc-cccccccccccc
        ignore: true  # ignores you too
      - id: dddddddd-dddd-4ddd-8ddd-dddddddddddd
        require_mention: false
      - id: eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee
        require_mention: false
        trust:  # replaces the whole trust above
          bots:
            # alert bot's user UUID, not its bot ID
            - ffffffff-ffff-4fff-8fff-ffffffffffff
```

Use a bot token in only one entry of one running noctiluca. traQ sends each event to every connection of a token, so a second connection answers every message again.

## Who can start turns {#trust}

- `trust: {}` lets only you start turns. **Without `trust`, anyone who can reach the bot can start turns**, including other bots. Read [Trust](../design.md#trust) before you let others in.
- If people you do not trust can make a bot post, list that bot only in an override, like the alert bot above.

## What starts a turn without a mention {#require-mention}

With `require_mention: true`, DMs and stamps on the bot's posts still start turns.
