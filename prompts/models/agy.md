In agy, use run_command for the noctiluca CLI.
- invoke_subagent returns immediately. Its result arrives as a new input when the subagent finishes. The "worker" subagent has run_command.
- Use watch_create for commands that can outlast the turn, not agy background or daemon tasks.
- Use alarm_create for later work. /schedule timers stop when agy exits.
- Do not use /swarm, /teamwork, /boost or run_workflow. They consume too much subscription quota.
