# Chat platform reference

What each platform's bot needs. [`messaging`](../configuration.md#messaging) holds the matching config keys.

## Slack

### Slack app manifest

[contrib/slack-app-manifest.yaml](https://github.com/motoki317/noctiluca/blob/main/contrib/slack-app-manifest.yaml) creates an app for one `messaging` entry, with Socket Mode, the messages tab, the bot scopes that noctiluca uses, and the message and reaction events.

For an existing app, enable **Interactivity & Shortcuts** to receive button clicks. Socket Mode needs no Request URL.

### Slack choice buttons

On a text post, `slack_send` accepts `choices`, a list of one to five button labels of up to 75 characters each. The first click that passes the channel's trust rules sends a new input to the agent in the post's thread. A click does not count as a mention.

Slack replaces the buttons with the user and their choice. `slack_edit` keeps the buttons or the recorded choice when changing the text.

### Slack user token scopes

The optional [`slack.user_token`](../configuration.md#slack) needs the user scopes commented out in the manifest. The [Quickstart](../quickstart.md#_2-create-the-slack-app) shows where to find the bot and app-level tokens.

### Slack link previews

Links in messages the bot posts stay clickable without link or media previews.

### Slack thread status

Slack clears a working status when the bot posts in the thread or after two minutes. When the main session calls `slack_set_status`, noctiluca refreshes the text every 90 seconds across turns. Refreshes stop when the bot posts, the main session sets an empty status, one hour passes since the last set, or noctiluca exits. For a top-level input, passing its message timestamp as both `timestamp` and `thread_ts` also stops refreshes on a top-level post in that channel.

After a progress post, the main session can set the status again. Subagents can use `slack_update_status` to change the text of an active status without extending the hour.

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

## One connection per token

Use each Discord or traQ bot token in only one `messaging` entry of one running noctiluca instance. Both platforms send each event to every connection of a token, so a second connection answers every message again.
