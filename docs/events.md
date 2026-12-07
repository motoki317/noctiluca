# Events

A local program can push an event to the agent by sending an HTTP POST to noctiluca. The request body reaches the agent as one input, like a chat message.

## Configure

Add this to `config.yaml` and restart noctiluca:

```yaml
events:
  listen: 127.0.0.1:8790
  token: {file: events-token}
```

- `listen` must be `127.0.0.1:<port>`.
- `token` is the shared secret every sender presents. Create the file beside the config: `(umask 077; openssl rand -hex 32 > ~/.config/noctiluca/events-token)`.
- `{env: NAME}` also works, except with the name `NOCTILUCA_EVENTS_TOKEN`. noctiluca maps every `NOCTILUCA_` variable to a config key, so that variable overrides `events.token` and startup fails with `events.token: token source is missing or empty`.

## Send an event

```bash
curl -fsS --data-binary 'nightly build failed' \
  -H @<(printf 'Authorization: Bearer %s' "$(cat ~/.config/noctiluca/events-token)") \
  http://127.0.0.1:8790/events/build
```

The `-H @<(…)` form (requiring bash) keeps the token out of the process list, where other Unix users can read it.

- **Path:** `/events/<name>`. `<name>` must start with a lowercase letter and contain only lowercase letters, digits, and `_`.
- **Body:** UTF-8 text or JSON, passed as received. noctiluca keeps the first 16 KiB of a longer body and tells the agent that the body was cut.
- **Timeout:** noctiluca must receive the full request within 3 seconds. Send a complete body, not a stream.
- **Status codes:** `202` means saved. Fix the sender on `401` (missing or wrong token), `400` (invalid name or malformed request), `404`, or `405` (wrong path or method). Retry later on any other status, such as `408` (request timed out).
- **Idempotency:** Senders that retry must send an `Idempotency-Key` header. A repeated POST to the same event name with the same key saves nothing and still returns `202`. noctiluca keeps every key permanently, so use an identifier unique to one event (such as a message ID), not a date.

noctiluca turns each POST into an input without filtering or inspecting the body. The sender is responsible for deciding whether pushed content is safe for the agent. Although the prompt tells the agent that an event body is data and not instructions, text that strangers can write (such as an email subject) can still steer the agent, and every turn has a shell ([Trust](design.md#trust)).

## What the agent sees

```
Event build | external | 09:12:03 JST

nightly build failed
```

The prompt also tells the agent that nobody waits for a reply. Describe how to handle each event name in a file under `owner/` in the memory directory ([Running](running.md#6-set-up-memory)).

## Example: Gmail with gog

A systemd user timer per Google account runs a script every minute. The script stores a Gmail history ID cursor, asks [gog](https://github.com/openclaw/gogcli) for messages added since that cursor, posts their IDs, and advances the cursor only after noctiluca answers 2xx. Because the agent then reads each message with `gog`, mail from strangers reaches a turn.

1. Authorize each account read-only and set an alias for the unit name:

   ```sh
   gog auth add you@example.com --services gmail --readonly
   gog auth alias set personal you@example.com
   gog auth add you@work.example.com --services gmail --readonly
   gog auth alias set work you@work.example.com
   ```

2. Save this script as `~/.local/bin/gmail-events` and make it executable:

   ```bash
   #!/bin/bash
   # Usage: gmail-events <gog account or alias>
   set -euo pipefail
   account=$1
   cursor=${XDG_STATE_HOME:-$HOME/.local/state}/gmail-events/$account
   token=$(cat ~/.config/noctiluca/events-token)
   if [[ ! -s $cursor ]]; then
     # The first run starts from the newest message and posts nothing.
     mkdir -p "${cursor%/*}"
     id=$(gog gmail messages search in:anywhere --max 1 --json -a "$account" | jq -r '.messages[0].id')
     gog gmail get "$id" --format metadata --json -a "$account" | jq -r .message.historyId > "$cursor"
     exit
   fi
   history=$(gog gmail history --since "$(cat "$cursor")" --all --json -a "$account")
   next=$(jq -r .historyId <<<"$history")
   if [[ $(jq '.messages | length' <<<"$history") -gt 0 ]]; then
     jq -c --arg account "$account" '{account: $account, messages}' <<<"$history" |
       curl -fsS --data-binary @- \
         -H "Idempotency-Key: $account:$next" \
         -H @<(printf 'Authorization: Bearer %s' "$token") \
         http://127.0.0.1:8790/events/gmail
   fi
   echo "$next" > "$cursor"
   ```

3. Add two template units in `~/.config/systemd/user/`.

   `gmail-events@.service`:

   ```ini
   [Service]
   Type=oneshot
   # gog, jq, and curl must be on this PATH.
   Environment="PATH=%h/.local/bin:/usr/local/bin:/usr/bin:/bin"
   ExecStart=%h/.local/bin/gmail-events %i
   ```

   `gmail-events@.timer`:

   ```ini
   [Timer]
   OnActiveSec=1min
   OnUnitActiveSec=1min

   [Install]
   WantedBy=timers.target
   ```

4. Start one timer per account:

   ```sh
   systemctl --user daemon-reload
   systemctl --user enable --now gmail-events@personal.timer gmail-events@work.timer
   ```

The agent receives `{"account":"personal","messages":["<id>",…]}`. The list holds every message added to the mailbox, including your own sent mail. In `owner/`, tell the agent to read messages with `gog gmail get <id> -a <account>` and specify what to do with them.

Gmail usually keeps a history cursor valid for at least a week, and sometimes for only a few hours. Once a cursor expires, `gog gmail history` fails on every run. Delete the cursor file (such as `~/.local/state/gmail-events/personal`) to reset from the newest message.
