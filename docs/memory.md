# Memory

The memory directory ([`memory.dir`](configuration.md#memory-dir), default `~/.config/noctiluca/memory` in the Quickstart) is a Git repository that noctiluca creates on the first run. The agent edits and commits it. [Design](design.md) explains how the agent organizes it.

## Write who the agent is and who you are

Write Markdown files in `owner/`, for example `owner/soul.md` and `owner/user.md`. noctiluca loads every file in `owner/` into the system prompt, and edits take effect after you restart noctiluca. The agent leaves `owner/` to you and owns every other file.

Edit and commit `owner/` directly in `memory.dir`, not in another clone or a web editor, because the agent can overwrite the remote (below).

## Back up to a Git remote

Add a private remote that noctiluca's Unix user can push to without a prompt:

```sh
cd ~/.config/noctiluca/memory
git remote add origin <url>
git push -u origin HEAD
```

The agent pushes after each commit. When the remote rejects a push, the agent overwrites the remote with its local history (`git push --force-with-lease`), dropping commits pushed from elsewhere.

## Add your own steps

The [heartbeat](configuration.md#heartbeat) and the nightly [rest](configuration.md#rest) follow procedures that noctiluca ships: [heartbeat.md](https://github.com/motoki317/noctiluca/blob/main/pkg/usecase/memory/heartbeat.md) and [rest.md](https://github.com/motoki317/noctiluca/blob/main/pkg/usecase/memory/rest.md). To add steps, write them in `procedures/heartbeat.md` or `procedures/rest.md` in `memory.dir`. Name the section of the shipped procedure that your step joins, or quote the sentence that it replaces.
