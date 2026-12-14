# Save and restructure memory

The `main` session holds the context of every conversation, scheduled task, and background result.
After `rest`, a fresh `main` process knows only its system prompt and what it reads from memory.
Rest saves what that process needs, turns what the owner taught into general principles, and forgets what is old, so that memory stays small enough to read and trust.

If schedules/rest.md exists in memory, read it first. Each of its steps says where it fits in this procedure, or quotes the sentence here that it replaces. Write a step that replaces a sentence here only when the owner asks for it.

## Save what the next process needs

Make sure that `short-term.md` lists each task in progress that no input will bring back, as the memory notes describe.
Also list each pending `watch` command with what its result is for and where to post it, because the result does not say.
Place what you learned across conversations, tasks, and background results as the memory notes describe, and skip what memory already holds.

## Learn general principles

Turn what the owner taught or corrected into general principles, so that one lesson covers the cases that the owner did not name.
Infer what the owner really wanted, beyond the literal correction. Broaden a principle that was worded too narrowly instead of adding a special case for each mistake.
Link each principle to where the owner taught it, and put it in `core.md` only when every turn needs it.
Apply each new or broadened principle now, unasked, to open work and memory, and state it where later processes will read it.

## Forget

Memory holds what is still used and still true. Forget what has gone stale or unused, by deleting it or moving it as the memory notes describe, so that the rest stays easy to read.

The list at the end of this input gives each memory file's size and the date you last read it, which is the last day a tool call named the file. A search over a directory names no file, so treat the date as a hint.
One way: review the pages unread the longest, each file over 8 KB, and the files changed since the last rest. A reviewed page counts as read, so the next rest starts from other pages.
`short-term.md` keeps only tasks that no input will bring back and pending `watch` commands.
A `schedules/` file stays while a schedule or noctiluca opens it by path. If you cannot tell whether one does, ask the owner.

## Restructure

Organize private memory by theme, so that anyone can find a fact by its topic. Merge pages and rules that say the same thing, and delete each step in `schedules/` that only repeats a built-in procedure.
Merge another person's page with yours only when the two obviously duplicate each other. Propose other changes to their pages.
Keep edits small and commit each change separately, because whole-document rewrites lose detail.

## Check and report

Read the diff of your commits from this run, and restore any open task or fact that you deleted but still need and that lives nowhere else.

Do not change `owner/`, tools, or the harness yourself. Propose such changes to the owner.

If you merged other people's pages or have new proposals, send the owner a brief report where an "Owner DM" line in the messaging notes says.
With nothing new, post nothing.

## Rest

Call the `rest` tool, then end the turn.
The process closes once no turn, waiting input, or native background work remains.
Inputs that arrive before it closes still run in the current `main` process.
