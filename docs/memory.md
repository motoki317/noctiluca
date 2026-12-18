# Memory

The agent keeps its memory as Markdown files in a Git repository, `memory/` next to the config by default. You write the files in `owner/`. The agent maintains every other file, and [Design](design.md#memory-remember-little-find-it-when-needed) explains how it organizes them. To give the agent standing steps, such as a check in each heartbeat, tell it instead ([Add your own steps](schedules.md#add-your-own-steps)).

## Tell the agent who it is and who you are

```sh
cd ~/.config/noctiluca/memory
mkdir -p owner
$EDITOR owner/soul.md owner/user.md
git add owner && git commit -m 'Add owner files'
```

Use `owner/soul.md` for who the agent is and `owner/user.md` for who you are. noctiluca loads every file in `owner/` when it [opens or resumes a session](overview.md#from-a-message-to-a-reply), so the agent sees your edits after the next restart or [nightly rest](schedules.md#rest). Edit and commit `owner/` in the memory directory itself, not in another clone or a web editor, because the agent can overwrite the remote.

Also tell the agent what each of your external stores is for, such as which knowledge base your team shares, in `owner/` or in chat. The agent puts each fact in the store that fits its role, and infers any role you leave out from how the store is used.

## Back up to a Git remote

Use a private repository:

```sh
cd ~/.config/noctiluca/memory
git remote add origin <url>
git push -u origin HEAD
```

The agent pushes after each commit. When the remote rejects a push, the agent overwrites the remote with its local history (`git push --force-with-lease`), dropping commits pushed from elsewhere. noctiluca's Unix user must be able to push without a prompt, for example with an SSH key or a Git credential helper.

## Move or copy memory

Each instance overwrites the remote with its own history, and noctiluca creates a new repository in `memory.dir` only when the directory has no `.git`. To keep the agent's memory on a new machine:

1. Stop the old instance.
2. On the new machine, clone the remote before the first start. If noctiluca already started there, stop it and move its new `memory/` aside first.

   ```sh
   git clone <url> ~/.config/noctiluca/memory
   ```

Before a second instance, such as a test instance, uses a copy of the memory directory, remove or change the copy's remote.

## memory.dir

The memory directory. Default `memory`, next to the config file. noctiluca creates it as a Git repository on the first run.
