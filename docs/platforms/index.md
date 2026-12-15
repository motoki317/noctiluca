# Chat platforms

`messaging` is a list with one entry per chat bot. Each entry sets the keys on this page and one platform block: [Slack](slack.md), [Discord](discord.md), or [traQ](traq.md).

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

noctiluca sends its own failures as a DM to the owner of the first entry.

## name

**Required.** A unique name matching `^[a-z][a-z0-9_]*$`. It prefixes the entry's tool names (`slack_send`) and the conversations stored in the database, so renaming an entry detaches its history.

## type

**Required.** `slack`, `discord`, or `traq`. Set only the platform block that matches the type.

## owner

**Required.** Your user ID on the platform. The owner is always trusted. Each platform page shows where to find the IDs that `owner`, `trust`, and `conversations` take.

## trust

Who can start turns. Every turn can run shell commands, so read [Trust](../design.md#trust) before you widen it.

| Value | Who can start turns |
|---|---|
| omitted | Anyone who can reach the bot |
| `trust: {}` | Only the owner |
| `trust` with `users`, `groups`, or `bots` | The owner and the listed senders |

`trust: null` is an error. To list senders:

```yaml
    trust:
      users:
        - U0123FRIEND
      groups:
        - S0123TEAM
```

- `users`: user IDs.
- `groups`: Slack user group IDs, Discord role IDs, or traQ group UUIDs.
- `bots`: the user IDs or bot IDs of bot senders.

noctiluca trusts a bot in `bots` in every channel. If people you do not trust can make a bot post, list that bot only in a [conversation override](#conversations).

## require_mention

Default `false`, which also lets every top-level post in a channel that the bot joined start a turn. When `true`, channels in the entry start turns only for:

- a mention of the bot
- a post in a thread the bot takes part in
- a reaction to the bot's post, or on Slack a click on choice buttons that the bot posted

A top-level post without a mention does not start a turn, even from the owner. DMs always start turns. To change this for one channel, set `require_mention` in [`conversations`](#conversations).

## conversations

Overrides for single channels or DMs. Each override also covers the threads in that conversation.

```yaml
    require_mention: true
    conversations:
      - id: C0123NOISY
        ignore: true
      - id: C0123TEAM
        require_mention: false
      - id: C0123ALERTS
        trust:
          groups:
            - S0123ONCALL
          bots:
            - U0123ALERTBOT
```

| Key | Description |
|---|---|
| `id` | **Required.** The channel ID, unique within the entry. |
| `ignore` | `true` ignores every message, including the owner's. An ignored conversation allows only `id` and `ignore`. |
| `require_mention` | Replaces the entry's [`require_mention`](#require-mention) in this conversation. Omit it to keep the entry's value. |
| `trust` | Replaces the entry's `trust` in this conversation. Omit it to keep the entry's `trust`. |

## Messages sent while noctiluca was down

When an entry connects, noctiluca reads the messages posted since the last message it stored in each conversation it knows, and in the owner DM. It reads at most the last 24 hours and 200 messages per conversation, and handles each new message as if it had just arrived. With a new database, it knows only the owner DM, so it handles up to 200 messages from the last 24 hours of old DMs.

## One running entry per token

Use each Discord or traQ bot token in only one entry of one running noctiluca instance. Both platforms send each event to every connection of a token, so a second connection answers every message again.
