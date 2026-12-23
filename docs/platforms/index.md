# Chat platforms

`messaging` is a list with one entry per chat bot. Each entry sets one platform block and the keys on this page. Open your platform page for bot setup, a complete entry, and ID formats: [Slack](slack.md), [Discord](discord.md), or [traQ](traq.md). Write each token as in [Tokens](../configuration.md#tokens).

noctiluca sends its own failures as a DM to the owner of the first entry.

## name

**Required.** A unique name matching `^[a-z][a-z0-9_]*$`. It prefixes the entry's tool names (`<name>_send`) and the conversations stored in the database, so renaming an entry detaches its history.

## type

**Required.** `slack`, `discord`, or `traq`. Set only the platform block that matches the type.

## owner

**Required.** Your user ID on the platform. The owner is always trusted. When the bot connects, it [catches up on missed messages](../overview.md#startup), including those in the owner DM.

## trust

Who can start turns. Read [Trust](../design.md#trust) before you widen it.

| Value | Who can start turns |
|---|---|
| omitted | Anyone who can reach the bot |
| `trust: {}` | Only the owner |
| `trust` with `users`, `groups`, or `bots` | The owner and the listed senders |

`trust: null` is an error. Each of the three keys is a list of IDs:

- `users`: people.
- `groups`: groups of people. Each member is trusted.
- `bots`: bot senders.

A bot in the `trust.bots` of the entry is trusted in every channel. If people you do not trust can make a bot post, list that bot only in an [override](#overrides).

## require_mention

Default `false`. With `false`, every top-level post in a channel that the bot joined can start a turn. When `true`, channels in the entry start turns only for:

- a mention of the bot
- a post in a thread the bot takes part in
- a reaction to the bot's post

A top-level post without a mention does not start a turn, even from the owner. DMs always start turns. To change this for one channel, set `require_mention` in [`overrides`](#overrides).

## overrides

A list of settings for single channels or DMs that replace the settings of the entry. Each override also covers the threads in that conversation.

| Key | Description |
|---|---|
| `id` | **Required.** The channel or DM ID, unique within the entry. |
| `ignore` | `true` ignores every message, including the owner's. An ignored conversation allows only `id` and `ignore`. |
| `require_mention` | Replaces the entry's [`require_mention`](#require-mention) in this conversation. Omit it to keep the entry's value. |
| `trust` | Replaces the entry's whole [`trust`](#trust) in this conversation, so list every sender you want to keep. Omit it to keep the entry's `trust`. |
