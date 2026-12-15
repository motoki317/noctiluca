# Gmail events with gog

A systemd user timer per Google account runs `gmail-events` every minute. The script asks [gog](https://github.com/openclaw/gogcli) for Gmail messages added since its last run and posts their IDs to noctiluca's [events endpoint](https://noctiluca.toki317.dev/events.html). The agent then reads each message with `gog`, so mail from strangers reaches a turn.

1. Set up [events](https://noctiluca.toki317.dev/events.html#set-up) with `listen: 127.0.0.1:8790` and the token in `~/.config/noctiluca/events-token`.
2. Authorize each account read-only and give it an alias for the unit name:

   ```sh
   gog auth add you@example.com --services gmail --readonly
   gog auth alias set personal you@example.com
   ```

3. Install the script and the units, and start one timer per account:

   ```sh
   install -m 755 gmail-events ~/.local/bin/
   install -m 644 gmail-events@.service gmail-events@.timer ~/.config/systemd/user/
   systemctl --user daemon-reload
   systemctl --user enable --now gmail-events@personal.timer
   ```

4. In `owner/` of the memory directory, tell the agent to read messages with `gog gmail get <id> -a <account>`, and what to do with them.

The agent receives `{"account":"personal","messages":["<id>",…]}`. The list holds every message added to the mailbox, including your own sent mail.

Gmail usually keeps a history cursor valid for at least a week, and sometimes for only a few hours. Once a cursor expires, `gog gmail history` fails on every run. Delete the cursor file (such as `~/.local/state/gmail-events/personal`) to restart from the newest message.
