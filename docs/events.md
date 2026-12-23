# Events

A program can start a turn with an HTTP POST. The agent receives the request body as input, like a chat message.

## Set up

1. Create the token that every sender presents:

   ```sh
   (umask 077; openssl rand -hex 32 > ~/.config/noctiluca/events-token)
   ```

2. Add `events` to `config.yaml`:

   ```yaml
   events:
     listen: 127.0.0.1:8790  # off unless set. Port 0 is not allowed
     token:
       file: events-token
   ```

3. Restart noctiluca.
4. Tell the agent in chat what to do with each event, for example: "When a `build` event reports a failure, find the cause."

::: warning
Anyone with the token can start a turn ([Trust](design.md#trust)), and HTTP sends the token in plain text. Set `listen` only to the address that your senders need. If requests cross a network, put a TLS proxy in front of noctiluca. For Docker, see [Publish the events port](service/docker.md#publish-the-events-port).
:::

## Send an event

```bash
curl -fsS --data-binary 'nightly build failed' \
  -H @<(printf 'Authorization: Bearer %s' \
    "$(cat ~/.config/noctiluca/events-token)") \
  -H 'Idempotency-Key: build-1234' \
  http://127.0.0.1:8790/events/build
```

- `build` is the event name: lowercase letters, digits, and `_`, starting with a letter.
- `-H @<(…)` keeps the token out of the process list, where other users could read it.
- noctiluca permanently drops requests that repeat an `Idempotency-Key` for the same event name. Use an ID of the event itself, not a date. A sender that does not retry can omit this header.
- The agent receives the first 16 KiB of the request body as unfiltered text. Text that strangers can write, such as an email subject, can steer the agent.

| Status | Meaning |
|---|---|
| `202` | Saved, or a repeated `Idempotency-Key` |
| `400`, `401`, `404`, `405` | The request is wrong. Fix the sender |
| Any other | Retry later. `408` means that the request took more than 3 seconds |

For a complete sender that handles new Gmail messages, see [contrib/gmail-events](https://github.com/motoki317/noctiluca/tree/main/contrib/gmail-events).
