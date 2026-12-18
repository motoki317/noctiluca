Resume the work waiting on this watch: {{if .Rerun}}to preserve the wait after a restart, noctiluca ran the command again. {{end}}{{printf "%q" .Command}} {{if .Interrupted}}was interrupted by a restart, so its exit code is unknown{{else if .Error}}failed to start: {{.Error}}{{else}}{{if .TimedOut}}timed out at {{.TimedOut}}{{else}}exited with code {{.Code}}{{end}}
{{.Output}}{{end}}
