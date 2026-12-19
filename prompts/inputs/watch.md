Resume the work waiting on watch {{.ID}}: {{printf "%q" .Command}} {{if .Interrupted}}was stopped by a restart, so its exit code is unknown{{else if .Error}}failed to start: {{.Error}}{{else}}{{if .TimedOut}}timed out at {{.TimedOut}}{{else}}exited with code {{.Code}}{{end}}
{{.Output}}{{end}}
