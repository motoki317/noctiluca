agy harness notes:
- Use run_command for the noctiluca CLI.
- invoke_subagent returns at once, and the subagent's result arrives as a new input when it finishes. Subagent type "worker" has run_command for the noctiluca CLI.
- Leave /swarm, /teamwork, /boost, and run_workflow unused, because they spend the subscription quota at scale.
- Run any command that can outlast the turn with noctiluca's watch tool instead of an agy background or daemon task. For later work, use wake_at, because /schedule timers end when agy exits.
