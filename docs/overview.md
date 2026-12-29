# How noctiluca works

Everything that reaches the agent goes through one inbox to one session, which runs one turn at a time.

<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 440 264" role="img" aria-labelledby="flow-title flow-desc" style="display:block;width:100%;max-width:540px;margin:24px auto">
  <title id="flow-title">How inputs reach the agent</title>
  <desc id="flow-desc">Chat, procedures, webhooks, watches, alarms and continuations share one inbox. One session passes inputs to the model, which posts through messaging tools.</desc>
  <defs>
    <marker id="flow-arrow" viewBox="0 0 8 8" markerWidth="5" markerHeight="5" refX="7" refY="4" orient="auto">
      <path d="M0 0 8 4 0 8Z" fill="currentColor"/>
    </marker>
  </defs>
  <g fill="none" stroke="currentColor" stroke-width="1.5">
    <path d="M148 22H190V242H148 M148 66H190 M148 110H190 M148 154H190 M148 198H190"/>
    <g marker-end="url(#flow-arrow)">
      <path d="M190 22H240"/>
      <path d="M338 42V74"/>
      <path d="M338 116V148"/>
      <path d="M338 190V222"/>
    </g>
  </g>
  <g fill="var(--vp-c-bg-soft)" stroke="var(--vp-c-divider)">
    <rect x="2" y="5" width="146" height="34" rx="7"/>
    <rect x="2" y="49" width="146" height="34" rx="7"/>
    <rect x="2" y="93" width="146" height="34" rx="7"/>
    <rect x="2" y="137" width="146" height="34" rx="7"/>
    <rect x="2" y="181" width="146" height="34" rx="7"/>
    <rect x="2" y="225" width="146" height="34" rx="7"/>
    <rect x="242" y="150" width="192" height="40" rx="7"/>
    <rect x="242" y="224" width="192" height="38" rx="7"/>
  </g>
  <g fill="var(--vp-c-brand-soft)" stroke="var(--vp-c-brand-1)">
    <rect x="242" y="2" width="192" height="40" rx="7"/>
    <rect x="242" y="76" width="192" height="40" rx="7"/>
  </g>
  <g text-anchor="middle" font-size="16" fill="currentColor">
    <text x="75" y="28">Chat</text>
    <text x="75" y="72">Procedures</text>
    <text x="75" y="116">Webhook</text>
    <text x="75" y="160">Watches</text>
    <text x="75" y="204">Alarms</text>
    <text x="75" y="248">Continuation</text>
    <text x="338" y="28" font-weight="600">One inbox</text>
    <text x="338" y="102" font-weight="600">One session</text>
    <text x="338" y="176">Model</text>
    <text x="338" y="249">Messaging tools</text>
  </g>
</svg>

## From a message to a reply

1. noctiluca checks the sender against the rules of your [platform](platforms/) and queues the message.
2. The model reads the message with a [header](reference/prompts.md#chat) that names the sender and the conversation. If no session is open, noctiluca first opens or resumes one with the [session instructions](reference/prompts.md#session-instructions) and the agent's memory.
3. The model works and posts to chat with [tools](reference/tools.md). Its final text stays private.

A turn can cover several messages. If a message arrives during a turn, the [model CLI](models/) decides whether the agent reads it in that turn or the next.

## What brings work back

| Trigger | What the agent receives |
|---|---|
| [Heartbeat](schedules.md#heartbeat) | Light upkeep, with the steps that you added |
| [Nightly rest](schedules.md#rest) | A review of the day, which ends the session |
| [Alarm](schedules.md#alarms) | The prompt that the agent wrote for that time |
| [Webhook](events.md) | The event name and the request body |
| [Watch](reference/tools.md#core-watch-create) | The exit code and output of a command that ran outside the turn |
| [Background subagent or command](reference/prompts.md#model-adapters) | Its result, from the model CLI |

## Compaction

At 200,000 context tokens, noctiluca [tells the agent](reference/prompts.md#context) to compact the session at the next good break. A FreeHand agent shortens its own transcript instead.

## Shutdown and restart

A shutdown stops the model CLI and every command that the agent started. After the restart:

| Before the shutdown | After the restart |
|---|---|
| Session | It resumes with its history. |
| Message that the model had not read | It runs as usual. |
| Interrupted turn | noctiluca asks the agent once to [finish the work](reference/prompts.md#continuation). |
| Subagent or background command | It does not run again. With Claude Code, Codex, and OpenCode, noctiluca asks the agent to continue it. With [agy](models/agy.md), noctiluca does so only for daemon commands. Otherwise, noctiluca asks only if a turn was also interrupted. |
| Watch | It does not run again. The agent receives a result that says so. |
| Alarm | It stays. An alarm that came due during downtime arrives at once. |

### Messages sent while noctiluca was down {#startup}

noctiluca reads up to 200 messages from the last 24 hours in the owner DM and in each conversation that it already knows. With a new database, that includes old messages in the owner DM.

## Failed turns

If a turn fails (for example, during an API outage), the `owner` of the first `messaging` entry receives a notice. noctiluca asks the agent to continue at the next full hour.
