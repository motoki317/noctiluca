# How noctiluca works

One agent handles every conversation, procedure, alarm and background result in one session. It runs one turn at a time. A turn can cover several inputs.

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

## Startup

noctiluca opens its database and memory repository, registers the [built-in tools](reference/tools.md), connects to external MCP servers and installs the configured schedules. It starts listening for chat messages and, if enabled, [webhooks](events.md), then waits until work arrives before opening a model session.

When a chat connection opens, noctiluca catches up from the last stored message in each known conversation and the owner DM. It reads up to 200 messages per conversation from the last 24 hours. With an empty database, that includes old messages in the owner DM.

## From a message to a reply

1. The chat adapter filters thread replies and reactions. noctiluca checks the [sender and conversation rules](platforms/#trust) and queues accepted messages in SQLite. It checks access again before delivery.
2. The inbox dispatches ready inputs in order of ready time, then insertion. Procedures and alarms have no special priority. noctiluca adds the [input header](reference/prompts.md#chat), including the sender, conversation and IDs the agent needs to reply.
3. If no model session is open, noctiluca opens or resumes one with the [session instructions](reference/prompts.md#session-instructions). It reads memory when it opens the session, not on each message.
4. The model decides what to do. The agent posts to chat through messaging tools. The model's final text stays private.

A message can arrive mid-turn. Claude Code can read it after the current tool call. agy inserts it after the current step. FreeHand batches waiting inputs for the next turn.

## What brings work back

| Trigger | What the agent receives |
|---|---|
| [Heartbeat](schedules.md#heartbeat) | A [light upkeep pass](reference/prompts.md#heartbeat) over followups, cleanup and memory. |
| [Nightly rest](schedules.md#rest) | A [deeper review](reference/prompts.md#rest) of the session, corrections and memory. The agent calls `session_rest` to close the session once idle. The next input starts fresh. |
| [Alarm](schedules.md#alarms) | The prompt at the requested time, once or on a repeating schedule. |
| [Webhook](events.md) | The event name, time and request body. |
| [`watch_create`](reference/tools.md#core-watch-create) | The watch ID, command, exit code or timeout, and output tail. If a restart stops the command, the result says so. Every watch has a timeout (1s to 168h). |
| [Background subagent or command](reference/prompts.md#model-adapters) | Its result, delivered by the model CLI. The main session can work on other inputs in the meantime. If a restart stops it, the agent receives a [continuation](#shutdown-and-restart). |

## Compaction

When Claude Code or agy reports at least 200,000 context tokens, noctiluca adds a [context notice](reference/prompts.md#context) to the next input. The model chooses a break to call `session_compact`. The CLI summarizes the session between turns. FreeHand manages its own transcript.

To restore context, noctiluca includes every followup on the first input of a new or resumed session, after a successful compaction and whenever the reported context shrinks. It ignores zero readings because they can mean the size is unknown. Otherwise, it includes the list on the next input after 15 minutes. Heartbeat and rest always include the list and reset the interval when it is nonempty.

## Shutdown and restart

On shutdown, noctiluca closes tool access, stops the model CLI and its background jobs, and cancels watched commands. After a restart, noctiluca reports each unfinished watch as stopped. It does not run the command again.

Inputs the CLI had not started return to the queue. Replaying a started input can post the same reply twice. If a turn was interrupted after its opening input started, noctiluca instead sends at most one [continuation](reference/prompts.md#continuation) asking the agent to finish the work.

The agent also receives the continuation if subagents or background commands were running, even between turns, because their results will not arrive. Only Claude Code reports its background work to noctiluca.
