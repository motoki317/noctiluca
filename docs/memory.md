# Memory

The agent keeps its memory as Markdown files in a Git repository, `~/.config/noctiluca/memory` in the [Quickstart](quickstart.md). [Memory directory](reference/memory.md) lists the files that you can write.

## Tell the agent who it is and who you are

```sh
cd ~/.config/noctiluca/memory
mkdir -p owner
$EDITOR owner/soul.md owner/user.md
git add owner && git commit -m 'Add owner files'
```

Restart noctiluca to load these files. To add your own steps to the heartbeat or the nightly rest, write [`procedures/heartbeat.md`](reference/memory.md#procedures-heartbeat-md) or [`procedures/rest.md`](reference/memory.md#procedures-rest-md) the same way.

## Back up to a private Git remote

```sh
cd ~/.config/noctiluca/memory
git remote add origin <url>
git push -u origin HEAD
```

The agent pushes after each commit and [can overwrite the remote](reference/memory.md#git-remote).
