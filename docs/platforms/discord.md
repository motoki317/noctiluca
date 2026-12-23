# Discord

One `messaging` entry connects one Discord bot and decides who can start turns with it.

## Create the bot

1. In the [Discord Developer Portal](https://discord.com/developers/applications), create an application with a bot.
2. Turn on the **Message Content** intent. Turn on **Server Members** too if `trust.groups` lists roles. Turn off **Public Bot**, so others cannot add the bot to their servers.
3. Invite the bot with the `bot` scope and these permissions: View Channels, Send Messages, Send Messages in Threads, Create Public Threads, Read Message History, Add Reactions, Attach Files, and Embed Links.
4. Deny the bot View Channels where it does not work. A message in any channel that it can see can start a turn.
5. Save its token next to the config file. After the `cat` command, paste the token, then press Enter and Ctrl-D:

   ```sh
   cd ~/.config/noctiluca
   (umask 077; cat > discord-bot-token)
   ```

## Config

Only `name`, `type`, `owner`, and `token` are required. For a bot that only you can use, set `trust: {}`. To copy the ID of a user, role, or channel, turn on [Developer Mode](https://support.discord.com/hc/en-us/articles/206346498) and right-click it. Quote every ID.

```yaml
messaging:
  - name: discord
    type: discord
    owner: "123456789012345678"  # your user ID
    discord:
      token:
        file: discord-bot-token  # next to this config, or env: NAME
    trust:  # who else can start turns. Without it, anyone can
      users:
        - "234567890123456789"
      groups:
        - "345678901234567890"  # role, read again every hour
    require_mention: true  # default false: no mention needed
    overrides:  # per channel or DM channel, with its threads
      - id: "456789012345678901"
        ignore: true  # ignores you too
      - id: "567890123456789012"
        require_mention: false
      - id: "678901234567890123"
        require_mention: false
        trust:  # replaces the whole trust above
          bots:
            - "789012345678901234"  # alert bot's user ID
```

Use a bot token in only one entry of one running noctiluca. Discord sends each event to every connection of a token, so a second connection answers every message again.

## Who can start turns {#trust}

- `trust: {}` lets only you start turns. **Without `trust`, anyone who can reach the bot can start turns**, including other bots. Read [Trust](../design.md#trust) before you let others in.
- If people you do not trust can make a bot post, list that bot only in an override, like the alert bot above.

## What starts a turn without a mention {#require-mention}

With `require_mention: true`, these still start turns:

- DMs
- posts in a thread that the bot created or joined, or that started from its post
- reactions to the bot's posts

A mention of a role or `@everyone` does not count as a mention of the bot.
