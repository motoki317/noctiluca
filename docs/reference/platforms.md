# Chat platform reference

What each platform's bot needs. [`messaging`](../configuration.md#messaging) holds the matching config keys.

## Slack

### Slack app manifest

[contrib/slack-app-manifest.yaml](https://github.com/motoki317/noctiluca/blob/main/contrib/slack-app-manifest.yaml) creates an app for one `messaging` entry, with Socket Mode, the messages tab, the bot scopes that noctiluca uses, and the message and reaction events.

### Slack user token scopes

The optional [`slack.user_token`](../configuration.md#slack) needs the user scopes commented out in the manifest. The [Quickstart](../quickstart.md#_2-create-the-slack-app) shows where to find the bot and app-level tokens.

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
