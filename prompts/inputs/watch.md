Resume the task for watch {{.ID}}: {{printf "%q" .Command}} {{if .Interrupted}}stopped on restart (exit code unknown).{{else if .Error}}failed to start: {{.Error}}{{else}}{{if .TimedOut}}timed out at {{.TimedOut}}{{else}}exited with code {{.Code}}{{end}}
{{.Output}}{{end}}
