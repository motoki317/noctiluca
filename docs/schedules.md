# Schedules

Each schedule sends the agent an input at set times, like a chat message: the [heartbeat](#heartbeat) for light upkeep, the nightly [rest](#rest) for a deeper review, and your own [alarms](#alarms).

## Add your own steps

Tell the agent the steps, for example in the owner DM: "In each heartbeat, also check the deploy queue." The agent writes the steps down, often in its [memory](memory.md), and links them from `core.md`. The [heartbeat procedure](reference/prompts.md#heartbeat) and the [rest procedure](reference/prompts.md#rest) read `core.md` and run the linked steps. The agent asks you before it removes a step that you added.

You can also edit `core.md` yourself. Commit the change in the memory directory. The heartbeat and the rest read it on their next run, and other turns after the next rest or restart.

## heartbeat

At each [heartbeat](reference/prompts.md#heartbeat), the agent runs the steps you added and reports anything that needs a person. Then it continues organizing memory and the facts it wrote in other stores, from where the last heartbeat or rest left off.

| Key | Description |
|---|---|
| `enabled` | Whether the heartbeat runs. Default `true`. |
| `interval` | Time between heartbeats. Default `1h`. |

## rest

At the time set by `cron` and `tz`, the agent [reviews the day’s work](reference/prompts.md#rest), reorganizes facts, and closes the session so the next input starts fresh. It pauses running subagents and background commands within minutes, and sets alarms to resume that work in the new session. [Watches](reference/tools.md#core-watch-create) keep running.

| Key | Description |
|---|---|
| `cron` | When to rest, as five cron fields. Default `0 4 * * *`. |
| `tz` | IANA time zone for `cron`. Default `UTC`. |

## Alarms

Ask the agent to set an alarm for a specific time or a repeating schedule. Tell it what to do and where to post. For example, “Every day at 09:00 in Tokyo, post the morning summary in our team channel.”

noctiluca stores alarms in the database, so they survive a restart. The agent can [list and delete alarms](reference/tools.md#core-alarm-list) without changing the heartbeat or rest. A one-time alarm disappears when noctiluca queues its prompt. A repeating alarm advances to its next run. To see the alarms from a terminal, run [`noctiluca alarm list`](configuration.md#database-path).
