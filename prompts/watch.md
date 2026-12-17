watch {{printf "%q" .Command}} {{if .Interrupted}}was interrupted by a restart, so its exit code is unknown{{else if .Error}}failed to start: {{.Error}}{{else}}exited with code {{.Code}}
{{.Output}}{{end}}
