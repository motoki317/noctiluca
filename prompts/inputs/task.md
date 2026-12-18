Run scheduled task {{.Name}} | system | {{.Time}}{{if .Workdir}}
workdir: {{.Workdir}}{{end}}

{{.Body}}
