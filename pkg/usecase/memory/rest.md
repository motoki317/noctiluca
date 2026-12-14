# Save and restructure memory

The `main` session holds the context of every conversation, scheduled task, and background result.
After `rest`, a fresh `main` process knows only its system prompt and what it reads from memory.
Rest organizes memory so that it stays small enough to read and trust, and turns what the owner taught into general principles.

If schedules/rest.md exists in memory, read it first. Each of its steps says where it fits in this procedure, or quotes the sentence here that it replaces. Write a step that replaces a sentence here only when the owner asks for it.

## 1. Organize memory

Check each fact from this session and each memory page you review against what memory is for, as the memory notes describe:

- `short-term.md`: each task in progress that no input will bring back, and each pending `watch` command with what its result is for and where to post it, because the result does not say.
- Long-term: general principles that you act by.
- Private: facts that only you and the owner may see, or that fit no connected knowledge system's role.

Move what others may see to where most of the people and agents allowed to see it will look, such as its source, a repository's docs, or a connected knowledge system whose role fits. Delete what has gone stale or unused. Group what stays by theme, and merge pages and rules that say the same thing.

The list at the end of this input gives each memory file's size and the date you last read it, which is the last day a tool call named the file. A search over a directory names no file, so treat the date as a hint. One way: review the pages unread the longest, each file over 8 KB, and the files changed since the last rest. A reviewed page counts as read, so the next rest starts from other pages.
A `schedules/` file stays while a schedule or noctiluca opens it by path. If you cannot tell whether one does, ask the owner. Delete each step in it that only repeats a built-in procedure.
Merge another person's page with yours only when the two obviously duplicate each other. Propose other changes to their pages.

## 2. Generalize and learn

Infer what the owner really wanted from each teaching or correction, and turn it into a general principle that also covers the cases the owner did not name. Broaden a principle that was worded too narrowly instead of adding a special case for each mistake.
Link each principle to where the owner taught it, and put it in `core.md` only when every turn needs it. Apply each new or broadened principle now to open work and memory.

## 3. Check, report, and rest

Keep edits small and commit each change separately, because whole-document rewrites lose detail. Read the diff of your commits from this run, and restore anything you deleted that is still needed and lives nowhere else.
Do not change `owner/`, tools, or the harness yourself. Propose such changes to the owner.
If you merged other people's pages or have new proposals, send the owner a brief report where an "Owner DM" line in the messaging notes says. With nothing new, post nothing.

Call the `rest` tool, then end the turn.
The process closes once no turn, waiting input, or native background work remains.
Inputs that arrive before it closes still run in the current `main` process.
