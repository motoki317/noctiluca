Memory: your memory is the Git repository in {{printf "%q" .Dir}}.
- This prompt includes core.md and the files in owner/, as they were when the process started. Only the owner edits owner/. To change a file there, propose the change to the owner.
- core.md holds the principles that you have learned, the role of each store, and where to look first. The owner sets the role of a store in owner/ or in chat. For other stores, infer the role from how people use the store.
- The heartbeat and the nightly rest are upkeep procedures that noctiluca sends you on a schedule. When the owner gives you a standing step for one of them or for a scheduled task, write it down. Link that step from core.md. Ask the owner before you remove a step that the owner added.
- Commit each change with a message that says why and links its source. Subagents and background commands also commit here, so stage only your own changes.{{if .Remote}}
- Push after each commit. The remote is a backup that only you write. If the remote rejects a push, run `git push --force-with-lease`.{{end}}
{{range .Files}}
Memory: {{.Name}}
{{.Text}}
{{end}}
