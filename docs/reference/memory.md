# Memory directory

The files in [`memory.dir`](../configuration.md#memory-dir) that you write or that change how the agent behaves. noctiluca creates the directory as a Git repository on the first run. [Design](../design.md) explains how the agent organizes the rest.

## owner/

Your files, such as `owner/soul.md` (who the agent is) and `owner/user.md` (who you are). noctiluca loads every file in `owner/` into the system prompt. Edits take effect after you restart noctiluca. The agent leaves `owner/` to you and owns every other file.

Edit and commit `owner/` directly in `memory.dir`, not in another clone or a web editor, because the agent can overwrite the remote.

## schedules/heartbeat.md

Your steps for the [heartbeat](../configuration.md#heartbeat), added to the [heartbeat procedure](https://github.com/motoki317/noctiluca/blob/main/pkg/usecase/memory/heartbeat.md) that noctiluca ships. Name the section of the shipped procedure that each step joins, or quote word for word the sentence that it replaces.

## schedules/rest.md

Your steps for the nightly [rest](../configuration.md#rest), added to the shipped [rest procedure](https://github.com/motoki317/noctiluca/blob/main/pkg/usecase/memory/rest.md) in the same way.

## Git remote

Optional. The agent pushes after each commit. When the remote rejects a push, the agent overwrites the remote with its local history (`git push --force-with-lease`), dropping commits pushed from elsewhere. noctiluca's Unix user must be able to push without a prompt.

A copy of the memory directory keeps the Git remote. Before another instance uses a copy, such as a test instance, remove or change its remote, or that instance overwrites the original's remote.
