# Events

A local program can push an event to the agent with an HTTP POST. The request body reaches the agent as one input, like a chat message.

## Configure

Create the token that every sender presents, add [`events`](configuration.md#events) to `config.yaml`, and restart noctiluca:

```sh
(umask 077; openssl rand -hex 32 > ~/.config/noctiluca/events-token)
```

```yaml
events:
  listen: 127.0.0.1:8790
  token:
    file: events-token
```

## Send an event

```bash
curl -fsS --data-binary 'nightly build failed' \
  -H @<(printf 'Authorization: Bearer %s' "$(cat ~/.config/noctiluca/events-token)") \
  http://127.0.0.1:8790/events/build
```

The `-H @<(…)` form keeps the token out of the process list. [Events API](reference/events.md) lists the rules for names, bodies, retries, and status codes, and shows what the agent sees. Describe how to handle each event name in a file under `owner/` in the [memory directory](memory.md).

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
