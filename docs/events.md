# Events

A program can push an event to the agent with an HTTP POST. The request body reaches the agent as one input, like a chat message.

## Set up

Create the token that every sender presents, add `events` to the config, and restart noctiluca:

```sh
(umask 077; openssl rand -hex 32 > ~/.config/noctiluca/events-token)
```

```yaml
events:
  listen: 127.0.0.1:8790
  token:
    file: events-token
```

| Key | Description |
|---|---|
| `listen` | `host:port` (for example, `127.0.0.1:8790` or `[::1]:8790`), with a fixed port from 1 to 65535. Events are off unless `listen` is set. |
| `token` | **Required** with `listen`. The [token](configuration.md#tokens) that every sender presents. |

::: warning
The bearer token is the only access check. HTTP sends the token and body in plain text. Anyone with the token can start a turn ([Trust](design.md#trust)).

Bind only to the address your senders need. For a sender on the [Docker host](service/docker.md#publish-the-events-port), publish the port with `-p 127.0.0.1:8790:8790`. For senders in other pods, restrict access with a NetworkPolicy. If requests cross a network, put a TLS proxy in front of noctiluca.
:::

Tell the agent how to handle each event name, as for a schedule ([Add your own steps](schedules.md#add-your-own-steps)).

## Send an event

```bash
curl -fsS --data-binary 'nightly build failed' \
  -H @<(printf 'Authorization: Bearer %s' "$(cat ~/.config/noctiluca/events-token)") \
  http://127.0.0.1:8790/events/build
```

The agent sees the [event header](reference/prompts.md#event) followed by `nightly build failed`.

noctiluca passes the body to the agent without filtering it. Text that strangers can write, such as an email subject, can steer the agent. The sender decides whether pushed content is safe for the agent.

[contrib/gmail-events](https://github.com/motoki317/noctiluca/tree/main/contrib/gmail-events) is a complete sender that posts new Gmail messages every minute.

## Request rules

```
POST /events/<name>
Authorization: Bearer <events.token>
Idempotency-Key: <key>   (optional)

<body>
```

### Event name

`<name>` must start with a lowercase letter and contain only lowercase letters, digits, and `_`.

### Authorization

Pass the token without putting it on the command line, where other Unix users can read it in the process list. In bash, the `-H @<(…)` form above does this.

### Body

UTF-8 text or JSON. If a body is longer than 16 KiB, noctiluca keeps the first 16 KiB and tells the agent that it cut the body.

### Timeout

noctiluca must receive the full request within 3 seconds. Send a complete body, not a stream.

### Idempotency-Key

Senders that retry must send it. A repeated POST to the same event name with the same key saves nothing and still returns `202`. noctiluca keeps every key permanently, so use an identifier unique to one event, such as a message ID, not a date.

### Status codes

| Status | Meaning | Sender action |
|---|---|---|
| `202` | Saved | Continue |
| `400` | Invalid name or malformed request | Fix the sender |
| `401` | Missing or wrong token | Fix the sender |
| `404`, `405` | Wrong path or method | Fix the sender |
| Any other | Such as `408` (request timed out) | Retry later |
