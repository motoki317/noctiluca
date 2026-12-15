# Chat platform reference

What each platform's bot needs. [`messaging`](../configuration.md#messaging) holds the matching config keys.

## Slack

### Slack app manifest

[contrib/slack-app-manifest.yaml](https://github.com/motoki317/noctiluca/blob/main/contrib/slack-app-manifest.yaml) creates an app for one `messaging` entry, with Socket Mode, the messages tab, the bot scopes that noctiluca uses, and the message and reaction events.

For an existing app, enable **Interactivity & Shortcuts** to receive button clicks. Socket Mode needs no Request URL.

Applying the manifest to an existing app replaces the app's scopes and removes any scopes that you added only in the app settings, so add them to the manifest first.

### Slack choice buttons

On a text post, `slack_send` accepts `choices`, a list of one to five button labels of up to 75 characters each. The first click that passes the channel's trust rules sends a new input to the agent in the post's thread. A click does not count as a mention.

Slack replaces the buttons with the user and their choice. `slack_edit` keeps the buttons or the recorded choice when changing the text.

### Slack user token scopes

The optional [`slack.user_token`](../configuration.md#slack) needs the user scopes commented out in the manifest. The [Quickstart](../quickstart.md#_2-create-the-slack-app) shows where to find the bot and app-level tokens.

### Slack link previews

Links in messages the bot posts stay clickable without link or media previews.

### Slack thread status

The main session calls `slack_set_status` with the same `thread_ts` it will use for `slack_send`.

- **Thread reply:** Pass `thread_ts` to show a thread status. Slack clears the text when the bot posts in the thread or after two minutes, so noctiluca refreshes it every 90 seconds across turns. Refreshes stop if noctiluca exits. Subagents can change the text with `slack_update_status` without extending the one-hour limit.
- **Top-level reply:** Omit `thread_ts` and pass the input message's `timestamp` to add a temporary `:eyes:` reaction instead. Slack shows no thread status. noctiluca ignores `title`.

The bot stops refreshing the thread status or removes the reaction when it posts in the same place, the main session sets `status=""`, or one hour passes since the last set. Only a top-level post in the same channel counts for a reaction. After a progress post, the main session can set the status again.

## Discord

### Discord intents

- Message Content: required.
- Server Members: required if `trust.groups` lists Discord roles.

### Discord permissions

Invite the bot with the `bot` scope and these permissions: View Channels, Send Messages, Send Messages in Threads, Create Public Threads, Read Message History, Add Reactions, Attach Files, and Embed Links.

### Public Bot

Disable it so that others cannot add the bot to their servers.

### Discord channel visibility

A message in any channel that the bot can see can start a turn. Allow View Channels only in the channels where the bot works.

## traQ

### traQ bot mode

WebSocket.

### traQ events

Subscribe the bot to these events:

```
MESSAGE_CREATED  MENTION_MESSAGE_CREATED  MESSAGE_UPDATED  MESSAGE_DELETED
DIRECT_MESSAGE_CREATED  DIRECT_MESSAGE_UPDATED  DIRECT_MESSAGE_DELETED
BOT_MESSAGE_STAMPS_UPDATED
```

## Messages sent while noctiluca was down

When an adapter connects, it reads the messages posted since the last message that noctiluca stored for each conversation it knows, and the owner DM. It reads at most the last 24 hours and 200 messages per conversation, and handles each new message as if it had just arrived. With a new database, it knows only the owner DM and reads its last 24 hours, up to 200 messages.

When the Slack bot joins a channel, it reads recent messages there and delivers only those that mention it, such as the invitation.

## One connection per token

Use each Discord or traQ bot token in only one `messaging` entry of one running noctiluca instance. Both platforms send each event to every connection of a token, so a second connection answers every message again.
