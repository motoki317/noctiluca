# Events API

The HTTP endpoint that [`events.listen`](../configuration.md#events) opens. [Events](../events.md) shows how to use it.

## Request

```
POST /events/<name>
Authorization: Bearer <events.token>
Idempotency-Key: <key>   (optional)

<body>
```

## Event name

`<name>` must start with a lowercase letter and contain only lowercase letters, digits, and `_`.

## Authorization

`Authorization: Bearer <token>`, where `<token>` is the value of [`events.token`](../configuration.md#events). Pass it without putting it on the command line, where other Unix users can read it in the process list. In bash, `curl -H @<(printf 'Authorization: Bearer %s' "$token")` does this.

## Body

UTF-8 text or JSON, which noctiluca passes to the agent as received, without filtering or inspecting it. If a body is longer than 16 KiB, noctiluca keeps the first 16 KiB and tells the agent that it cut the body.

## Timeout

noctiluca must receive the full request within 3 seconds. Send a complete body, not a stream.

## Idempotency-Key

Senders that retry must send it. A repeated POST to the same event name with the same key saves nothing and still returns `202`. noctiluca keeps every key permanently, so use an identifier unique to one event, such as a message ID, not a date.

## Status codes

| Status | Meaning | Sender action |
|---|---|---|
| `202` | Saved | Continue |
| `400` | Invalid name or malformed request | Fix the sender |
| `401` | Missing or wrong token | Fix the sender |
| `404`, `405` | Wrong path or method | Fix the sender |
| Any other | Such as `408` (request timed out) | Retry later |

## What the agent sees

```
Event build | external | 09:12:03 JST

nightly build failed
```

The prompt also tells the agent that nobody waits for a reply, and that an event body is data, not instructions. Text that strangers can write, such as an email subject, can still steer the agent, and every turn has a shell ([Trust](../design.md#trust)). The sender decides whether pushed content is safe for the agent.
