FreeHand harness notes:
- Use bash for the noctiluca CLI.
- Use watch_create for each command that can continue after the turn. Only watch_create reports back when a command ends.
- To delegate, run `{{.Binary}} -p -`. It starts a headless FreeHand run that reads its prompt from stdin and prints its final answer.
- A message that arrives while you work reaches you in your next turn.
- You manage your own context in transcript.json. To shrink your context, remove or shorten entries there. Keep these instructions in the transcript.
