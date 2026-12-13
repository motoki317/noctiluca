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
	"github.com/motoki317/noctiluca/pkg/util/output"
)

const processWaitDelay = 2 * time.Second

func (s *session) command(ctx context.Context, args ...string) (*exec.Cmd, *output.Tail) {
	cmd := exec.CommandContext(ctx, s.prefix[0], slices.Concat(s.prefix[1:], args)...)
	cmd.Dir = s.workdir
	cmd.Env = append(cmd.Environ(), domain.HubBearerEnv+"="+s.bearer)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// FreeHand handles SIGINT by closing open tool calls in the transcript.
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = processWaitDelay
	stderr := &output.Tail{Bearer: s.bearer}
	cmd.Stderr = stderr
	return cmd, stderr
}

func waitCommand(cmd *exec.Cmd) error {
	err := cmd.Wait()
	// Descendants can retain pipes and the tool hub grant after the CLI exits.
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	return err
}

func commandError(err error, stderr *output.Tail) error {
	if tail := strings.TrimSpace(stderr.String()); tail != "" {
		return fmt.Errorf("%w: %s", err, tail)
	}
	return err
}

func (s *session) redact(text string) string {
	return output.Redact(text, s.bearer)
}
