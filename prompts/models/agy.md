agy harness notes:
- Use run_command for the noctiluca CLI.
- invoke_subagent returns at once. The result of the subagent arrives as a new input when the subagent finishes. Subagent type "worker" has run_command for the noctiluca CLI.
- Do not use /swarm, /teamwork, /boost, or run_workflow, because they use a large part of the subscription quota.
- Run any command that can continue after the turn with noctiluca's watch tool. Do not run it as an agy background or daemon task. For later work, use alarm_create, because /schedule timers stop when agy exits.
