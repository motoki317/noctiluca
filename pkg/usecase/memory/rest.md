# Save and restructure memory

The `main` session holds the context of every conversation, scheduled task, and background result.
After `rest`, a fresh `main` process knows only its system prompt and what it reads from memory.

If schedules/rest.md exists in memory, read it first. Each of its steps says where it fits in this procedure, or quotes the sentence here that it replaces. Write a step that replaces a sentence here only when the owner asks for it.

## Save what the next process needs

Read `short-term.md` in full. Add each task in progress that it lacks and that no input will bring back, as the memory notes describe.
Add an entry for each pending `watch` command that says what its result is for and where to post it.

Place the facts learned across conversations, tasks, and background results by the rule in the memory notes.
Skip what memory already holds.

## Learn general principles

Read `core.md` before you edit it.
Compress the lessons in what the owner taught or corrected into general principles. Link each principle to where the owner taught it.
Place each principle by the rule in the memory notes: in `core.md` only when every turn needs it.
Infer what the owner really wanted, beyond the literal correction.
If a correction shows that a principle is worded too narrowly, broaden that principle to cover the intent.
Do not append a special case for each mistake.
Apply each new or broadened principle now, unasked, to open work, memory, and procedures.
State it where later processes will read it, so that they apply it to whatever they touch next (the boy scout rule).

## Give each item one home

Take each short-term entry:

- Keep a task in progress that no input will bring back, and the entry of each pending `watch`.
- Turn a check at a later time into a wake_at note, and delete the entry.
- Place what any other entry holds by the rule in the memory notes, and delete the entry. Finished work, offers, waits that an input ends and explains, logs of past reports, and superseded facts belong nowhere.

Read the destination file or page in full first.
Then add the item, update the entry that covers it, delete entries that it makes obsolete, or change nothing.

## Forget

The list of memory files at the end of this input gives the size of each file.
Review three pages under private/ or schedules/ with the oldest last commit, and each memory file that a commit changed in the last 24 hours.
For each fact on them, apply the rule in the memory notes: keep it, move it where the rule sends it, or delete it.
Keep the steps in a schedules/ file while a schedule or noctiluca opens that file by path. If you cannot tell whether one does, ask the owner.
Delete each page about a task that ended.
In each file over 8 KB, find the stale or misplaced facts that the memory notes say it holds, and delete or move them. Split a private/ page only when it covers two themes.

## Restructure

- Organize private memory by theme, so that anyone can find a fact by its topic.
- Keep a theme with several pages in one directory. Merge duplicate pages.
- Merge another person's page with yours only when the two obviously duplicate each other. Propose other changes to their pages.
- Merge rules that say the same thing. Move a rule that only one procedure needs into that procedure. Delete obsolete rules.
- Delete any step in schedules/rest.md that only repeats a step here.
- Move detail out of `core.md` and `short-term.md` to where it belongs.
- Commit each change separately. Keep edits small, because whole-document rewrites lose detail.

## Check and report

Read the diff of your commits from this run and the team pages you changed.
Check that every deleted open item is done, moved, or one that the memory notes keep out of short-term memory.
Check that every deleted fact is obsolete, kept elsewhere, or one that the rule places nowhere.
Restore anything else.

Do not change `owner/`, tools, or the harness yourself. Propose such changes to the owner.

If you merged other people's pages or have new proposals, send the owner a brief report.
Send it with the tool and channel that an "Owner DM" line in the messaging notes names.
With nothing new, post nothing.

## Rest

Call the `rest` tool, then end the turn.
The process closes once no turn, waiting input, or native background work remains.
Inputs that arrive before it closes still run in the current `main` process.
