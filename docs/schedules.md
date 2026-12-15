# Schedules

Each schedule sends the agent an input at set times, like a chat message.

## heartbeat

The heartbeat makes the agent check its open work regularly.

| Key | Description |
|---|---|
| `enabled` | Default `true`. |
| `interval` | Time between heartbeats. Default `1h`. |

To add your own steps, write `schedules/heartbeat.md` in the [memory directory](memory.md). Name the section of the shipped [heartbeat procedure](https://github.com/motoki317/noctiluca/blob/main/pkg/usecase/memory/heartbeat.md) that each step joins, or quote word for word the sentence that it replaces.

## rest

The nightly rest saves session context, turns your corrections into general rules, forgets what is old or unused, and starts a fresh session.

| Key | Description |
|---|---|
| `enabled` | Default `false`. |
| `cron` | When to rest, as five cron fields. Default `0 4 * * *`. |
| `tz` | IANA time zone for `cron`. Default `UTC`. |

To add your own steps, write `schedules/rest.md` in the memory directory, in the same way as for the shipped [rest procedure](https://github.com/motoki317/noctiluca/blob/main/pkg/usecase/memory/rest.md).

## cron

Scheduled tasks. Each sends its prompt to the agent on schedule.

```yaml
cron:
  - name: morning
    cron: '0 9 * * *'
    tz: Asia/Tokyo
    prompt: Read schedules/morning.md in your memory and follow it.
```

| Key | Description |
|---|---|
| `name` | **Required.** `heartbeat` and `rest` are reserved. |
| `cron` | **Required.** Five cron fields. |
| `tz` | **Required.** IANA time zone. |
| `prompt` | The text that the agent receives. |
| `workdir` | A path shown to the agent in the task input as a hint. The model still runs in `model.workdir`. |

The agent can also add and remove tasks with its `schedule_add` and `schedule_remove` tools. A task from the config returns on restart even if the agent removed it.
