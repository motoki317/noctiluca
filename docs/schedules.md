# Schedules

Each schedule sends the agent an input at set times, like a chat message: the [heartbeat](#heartbeat) for light upkeep, the nightly [rest](#rest) for a deeper review, and your own [cron](#cron) tasks.

## Add your own steps

Tell the agent the steps, for example in the owner DM: "In each heartbeat, also check the deploy queue." The agent keeps the steps in its [memory](memory.md) and links them from `core.md`, where the heartbeat, the rest, and each cron task find them on their next run. The agent fits each step into the shipped [heartbeat procedure](reference/prompts.md#heartbeat) or [rest procedure](reference/prompts.md#rest), and replaces one of their sentences only when you ask.

You can also edit `core.md` yourself. Commit the change in the memory directory. The heartbeat and the rest read it on their next run, and other turns after the next rest or restart.

## heartbeat

At each [heartbeat](reference/prompts.md#heartbeat), the agent moves open tasks forward, cleans up finished work, and fixes one thing in memory.

| Key | Description |
|---|---|
| `enabled` | Whether the heartbeat runs. Default `true`. |
| `interval` | Time between heartbeats. Default `1h`. |

## rest

At the time set by `cron` and `tz`, the agent [reviews the day’s work](reference/prompts.md#rest), updates memory, and closes the session so the next input starts fresh.

| Key | Description |
|---|---|
| `cron` | When to rest, as five cron fields. Default `0 4 * * *`. |
| `tz` | IANA time zone for `cron`. Default `UTC`. |

## cron

Scheduled tasks. Each sends its prompt to the agent on schedule.

```yaml
cron:
  - name: morning
    cron: '0 9 * * *'
    tz: Asia/Tokyo
    prompt: Post the morning summary.
```

| Key | Description |
|---|---|
| `name` | **Required.** Task name. `heartbeat` and `rest` are reserved. |
| `cron` | **Required.** Five cron fields. |
| `tz` | **Required.** IANA time zone. |
| `prompt` | The text that the agent receives. |
| `workdir` | A path shown to the agent in the task input as a hint. The model still runs in `model.workdir`. |

The agent can also add and remove tasks with its `schedule_add` and `schedule_remove` tools. A task from the config returns on restart even if the agent removed it.
