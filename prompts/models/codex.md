In Codex, use exec_command for the noctiluca CLI.
- To run a background command, set a short yield_time_ms. Leave its shell session open. Do not use nohup or &.
- Delegate with spawn_agent. Tell each subagent to return its result without posting. Do not use wait_agent.
- End your turn without waiting. Background commands and subagents report when they finish.
