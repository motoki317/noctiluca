# Schedules

Each schedule sends the agent an input at set times, like a chat message.

## heartbeat

The heartbeat makes the agent take a light upkeep pass at a regular interval: it moves open work forward, cleans up after finished tasks, and fixes one thing in memory.

| Key | Description |
|---|---|
| `enabled` | Default `true`. |
| `interval` | Time between heartbeats. Default `1h`. |

To add your own steps, see [Add your own steps](#add-your-own-steps).

## rest

The nightly rest takes the same upkeep pass in depth: it saves session context, turns your corrections into general rules, forgets what is old or unused, and then starts a fresh session. It always runs, at the time that `cron` and `tz` set.

| Key | Description |
|---|---|
| `cron` | When to rest, as five cron fields. Default `0 4 * * *`. |
| `tz` | IANA time zone for `cron`. Default `UTC`. |

To add your own steps, see [Add your own steps](#add-your-own-steps).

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
| `name` | **Required.** `heartbeat` and `rest` are reserved. |
| `cron` | **Required.** Five cron fields. |
| `tz` | **Required.** IANA time zone. |
| `prompt` | The text that the agent receives. |
| `workdir` | A path shown to the agent in the task input as a hint. The model still runs in `model.workdir`. |

The agent can also add and remove tasks with its `schedule_add` and `schedule_remove` tools. A task from the config returns on restart even if the agent removed it.

## Add your own steps

Tell the agent the steps, for example in the owner DM: "In each heartbeat, also check the deploy queue." The agent keeps the steps in its [memory](memory.md) and links them from `core.md`, the memory page that noctiluca loads into every system prompt. The heartbeat, the rest, and each cron task find their steps through these links.

The agent fits each step into the shipped [heartbeat procedure](https://github.com/motoki317/noctiluca/blob/main/pkg/usecase/memory/heartbeat.md) or [rest procedure](https://github.com/motoki317/noctiluca/blob/main/pkg/usecase/memory/rest.md), and makes a step replace one of their sentences only when you ask.

If you edit `core.md` yourself, commit the change in the memory directory. The heartbeat and rest read the new link on their next run, and other turns see it after the next rest or restart.
