package freehand

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/motoki317/noctiluca/pkg/domain"
)

const processWaitDelay = 2 * time.Second

func (s *session) command(ctx context.Context, args ...string) (*exec.Cmd, *stderrTail) {
	cmd := exec.CommandContext(ctx, s.prefix[0], slices.Concat(s.prefix[1:], args)...)
	cmd.Dir = s.workdir
	cmd.Env = append(cmd.Environ(), domain.HubBearerEnv+"="+s.bearer)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// FreeHand handles SIGINT by closing open tool calls in the transcript.
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = processWaitDelay
	stderr := &stderrTail{bearer: s.bearer}
	cmd.Stderr = stderr
	return cmd, stderr
}

func waitCommand(cmd *exec.Cmd) error {
	err := cmd.Wait()
	// Descendants can retain pipes and the tool hub grant after the CLI exits.
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	return err
}

func commandError(err error, stderr *stderrTail) error {
	if tail := strings.TrimSpace(stderr.String()); tail != "" {
		return fmt.Errorf("%w: %s", err, tail)
	}
	return err
}

func (s *session) redact(text string) string {
	return redact(text, s.bearer)
}

func redact(text, bearer string) string {
	if bearer == "" {
		return text
	}
	return strings.ReplaceAll(text, bearer, "[redacted]")
}

const stderrBytes = 4096

type stderrTail struct {
	bearer string
	data   []byte
}

func (t *stderrTail) Write(p []byte) (int, error) {
	n := len(p)
	limit := stderrBytes + len(t.bearer)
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

func (t *stderrTail) String() string {
	text := string(t.data)
	start := max(0, len(text)-stderrBytes)
	if start > 0 && t.bearer != "" {
		end := min(len(text), start+len(t.bearer)-1)
		if match := strings.LastIndex(text[:end], t.bearer); match >= 0 && match+len(t.bearer) > start {
			start = match
		}
	}
	return redact(text[start:], t.bearer)
}
