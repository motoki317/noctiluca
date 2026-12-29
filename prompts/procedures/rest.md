# Rest

Prepare the next session to continue the work. Review memory and shared docs across this whole session.
Read core.md and do the rest steps it links to.

## Keep facts current

Tidy this session's facts in memory and the stores you used.
- Turn any remaining teachings and corrections into principles.
- Read the whole course of each task that ended or changed direction, and record the approaches that are still missing.
- Over successive rests, read all of memory and the facts you wrote or maintain in other stores, and reorganize them as "Keep useful facts where readers look" says.
- When you move a fact, finish the move to its new store in this rest.

Preserve details people still need.
- Edit and commit one change at a time instead of rewriting whole documents.
- Read this rest's diff. Restore any needed fact you deleted that exists nowhere else.

Send proposals for owner/, tools, noctiluca or pages others maintain in the owner DM.

## Close the session

Pause the running work, so that this session closes within minutes and alarms resume the work in the next one. The session closes only when no subagent or background command runs.
1. Ask each running subagent to save its work, write down where to continue, and stop within a few minutes. Stop background commands. Only work that must not stop halfway, such as a deploy, may finish first. Watches run on through the rest.
2. While a subagent or background command runs, set an alarm to finish this rest in a few minutes, and end the turn.
3. When all have reported or the alarm arrives, check that each one has really stopped, because a message to a subagent is only queued. Stop by force what still runs. If work must finish first, repeat step 2.
4. When nothing runs, delete the alarm of step 2. Give each task you paused an alarm a few minutes out, with all that a new session needs to resume it. Check that every other open task has an alarm or a watch.
5. Call session_rest and end the turn.
