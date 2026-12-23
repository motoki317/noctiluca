# Memory

The agent keeps its memory as Markdown files in a Git repository. You write `owner/`, and the agent writes the rest:

```text
~/.config/noctiluca/memory/
├── owner/      who the agent is and who you are
├── core.md     principles it learned, and where to look first
└── …           what fits no ticket, doc, or other store
```

[Design](design.md#memory) explains why the agent keeps little here.

## Tell the agent who it is and who you are

After the first run, write any files you like in `owner/`:

```sh
cd ~/.config/noctiluca/memory
$EDITOR owner/soul.md  # who the agent is
$EDITOR owner/user.md  # who you are
git add owner && git commit -m 'Add owner files'
```

In those files, also describe what each shared doc, wiki, or tracker is for so that the agent writes each fact in the right one.

The agent reads these files after the next restart or [nightly rest](schedules.md#rest). Edit them only in `~/.config/noctiluca/memory`, not in another clone or a web editor, because the agent can overwrite the remote.

## Back up to a Git remote

Use a private repository:

```sh
cd ~/.config/noctiluca/memory
git remote add origin <url>
git push -u origin HEAD
```

The agent then pushes after each commit, so the user that runs noctiluca must be able to push without a prompt.

::: warning
Only one agent can use a remote. If the remote rejects a push, the agent overwrites it with `git push --force-with-lease`, and commits from elsewhere are lost.
:::

## Move or copy memory

To move the agent to a new machine, stop the old instance. Then clone the memory before the first start on the new machine:

```sh
git clone <url> ~/.config/noctiluca/memory
```

If noctiluca already started on the new machine, stop it and move its new `memory/` aside first.

If a second instance uses a copy, such as for a test, remove the copy's remote first:

```sh
git -C <copy> remote remove origin
```

## memory.dir

```yaml
memory:
  dir: memory  # default, next to the config file
```

noctiluca creates the repository if the directory has no `.git`.
