# Schedules

The agent receives input at set times: the heartbeat for light upkeep, the nightly rest for a deeper review, and the alarms that you request. The following YAML shows the defaults:

```yaml
heartbeat:
  enabled: true
  interval: 1h       # or 30m, 1h30m
rest:
  cron: "0 4 * * *"  # minute hour day month weekday
  tz: UTC            # IANA time zone, such as Asia/Tokyo
```

## heartbeat

At each [heartbeat](reference/prompts.md#heartbeat), the agent runs the steps that you added, reports what needs a person, and tidies its memory.

## rest

At each [rest](reference/prompts.md#rest), the agent learns from the day's corrections, reorganizes what it wrote, and closes the session so that the next input starts a fresh session. It pauses running subagents and background commands, and resumes them in the new session. Set `rest` to a time when nobody is waiting for the agent.

## Add your own steps

To add heartbeat or rest steps, tell the agent in chat. It writes them in its [memory](memory.md) and asks you before it removes a step:

> In each heartbeat, also check the deploy queue.

## Alarms

To schedule a one-time or recurring alarm, tell the agent when, what, and where to post:

> Every day at 09:00 in Tokyo, post the morning summary in our team channel.

Alarms survive a restart. To see them, ask the agent or run [`noctiluca alarm list`](configuration.md#open-work).
