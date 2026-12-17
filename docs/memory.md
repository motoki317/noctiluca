# Memory

The agent keeps its memory as Markdown files in a Git repository. You write the files in `owner/`. The agent owns every other file, and [Design](design.md) explains how it organizes them.

## memory.dir

The memory directory. Default `memory`, next to the config file. noctiluca creates it as a Git repository on the first run.

## Tell the agent who it is and who you are

```sh
cd ~/.config/noctiluca/memory
mkdir -p owner
$EDITOR owner/soul.md owner/user.md
git add owner && git commit -m 'Add owner files'
```

Use `owner/soul.md` for who the agent is and `owner/user.md` for who you are. noctiluca loads every file in `owner/` when it [opens or resumes a session](overview.md#from-a-message-to-a-reply). Restart noctiluca to load your edits. Edit and commit `owner/` in the memory directory itself, not in another clone or a web editor, because the agent can overwrite the remote.

To add your own steps to the heartbeat, the nightly rest, or a cron task, see [Add your own steps](schedules.md#add-your-own-steps).

## Back up to a Git remote

Use a private repository:

```sh
cd ~/.config/noctiluca/memory
git remote add origin <url>
git push -u origin HEAD
```

The agent pushes after each commit. When the remote rejects a push, the agent overwrites the remote with its local history (`git push --force-with-lease`), dropping commits pushed from elsewhere. noctiluca's Unix user must be able to push without a prompt.

A copy of the memory directory keeps the remote. Before another instance uses a copy, such as a test instance, remove or change its remote, or that instance overwrites the original's remote.
