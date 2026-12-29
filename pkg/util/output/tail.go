package output

import (
	"context"
	"log/slog"
	"os/exec"
	"strings"
	"time"
)

func Redact(text string, secrets ...string) string {
	for _, secret := range secrets {
		if secret != "" {
			text = strings.ReplaceAll(text, secret, "[redacted]")
		}
	}
	return text
}

const Limit = 4096

type Tail struct {
	Secrets []string
	Cut     bool
	data    []byte
}

func (t *Tail) CaptureStderr(cmd *exec.Cmd, secrets ...string) {
	t.Secrets = secrets
	cmd.Stderr = t
	if cmd.WaitDelay == 0 {
		cmd.WaitDelay = 250 * time.Millisecond
	}
}

func (t *Tail) WarnStartup(ctx context.Context, cli string) {
	if ctx.Err() != nil {
		return
	}
	if text := strings.TrimSpace(t.String()); text != "" {
		slog.WarnContext(ctx, "CLI startup failed", "cli", cli, "stderr", text)
	}
}

func (t *Tail) Write(p []byte) (int, error) {
	n := len(p)
	if len(t.data)+n > Limit {
		t.Cut = true
	}
	limit := Limit
	for _, secret := range t.Secrets {
		limit = max(limit, Limit+len(secret))
	}
	if len(p) >= limit {
		t.data = append(t.data[:0], p[len(p)-limit:]...)
	} else {
		if extra := len(t.data) + len(p) - limit; extra > 0 {
			copy(t.data, t.data[extra:])
			t.data = t.data[:len(t.data)-extra]
		}
		t.data = append(t.data, p...)
	}
	return n, nil
}

func (t *Tail) String() string {
	text := string(t.data)
	start := max(0, len(text)-Limit)
	for _, secret := range t.Secrets {
		if start == 0 || secret == "" {
			continue
		}
		end := min(len(text), start+len(secret)-1)
		if match := strings.LastIndex(text[:end], secret); match >= 0 && match+len(secret) > start {
			start = match
		}
	}
	return Redact(text[start:], t.Secrets...)
}
