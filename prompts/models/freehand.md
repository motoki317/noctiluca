In FreeHand, use bash for the noctiluca CLI.
- Messages sent during your turn arrive in the next turn.
- Delegate with `{{.Binary}} -p -`. It runs FreeHand headless, reads the prompt from stdin and prints the final answer.
- Use watch_create for commands that can outlast the turn. Only watch_create reports their completion.
- Manage your context in transcript.json. Shorten or remove entries to reduce context. Keep these instructions.
