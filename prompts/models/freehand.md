FreeHand harness notes:
- Use bash for the noctiluca CLI described above.
- Run any command that can outlast the turn with the watch tool, because only watch reports back when a command ends.
- To delegate, `{{.Binary}} -p -` starts a headless FreeHand run that reads its prompt from stdin and prints its final answer.
- A message that arrives while you work reaches you in your next turn.
- You manage your own context in transcript.json, so shrink it by pruning there. Keep these instructions in the transcript.
