// Pi RPC protocol (MIT): https://github.com/earendil-works/pi. See THIRD_PARTY_NOTICES.md.
package pi

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"slices"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/util/modelcli"
	"github.com/motoki317/noctiluca/pkg/util/output"
	"github.com/motoki317/noctiluca/pkg/util/shellquote"
	"github.com/motoki317/noctiluca/prompts"
)

var CLI = modelcli.CLI{
	Command: []string{"pi"},
	BinDir:  ".local/bin",
	Install: `set -eo pipefail
url=https://github.com/earendil-works/pi/releases/download/v1.12.0
case $(uname -s) in
  Linux) os=linux; check=(sha256sum -c);;
  Darwin) os=darwin; check=(shasum -a 256 -c);;
  *) echo "Unsupported Pi system: $(uname -s)" >&2; exit 1;;
esac
case $(uname -m) in
  x86_64) arch=x64;;
  aarch64|arm64) arch=arm64;;
  *) echo "Unsupported Pi architecture: $(uname -m)" >&2; exit 1;;
esac
file=pi-$os-$arch.tar.gz
mkdir -p ~/.local/bin ~/.local/share
tmp=$(mktemp -d ~/.local/share/.pi.XXXXXX)
trap 'rm -rf "$tmp"' EXIT
cd "$tmp"
curl -fsSLO "$url/$file"
curl -fsSL "$url/SHA256SUMS" | awk -v f="$file" '$2 == f {print $1 "  " f}' | "${check[@]}" -
tar -xzf "$file" -C ~/.local/share
ln -sfn ../share/pi/pi ~/.local/bin/pi`,
}

type adapter struct{ command []string }

func New(command []string) domain.ModelAdapter { return &adapter{command} }
func (*adapter) CanCompact() bool              { return true }

func (a *adapter) Open(ctx context.Context, c domain.ModelSessionConfig) (domain.ModelSession, error) {
	id := c.ResumeToken
	if _, err := uuid.Parse(id); err != nil {
		id = uuid.NewString()
	}
	notes := prompts.Render("pi", prompts.Command{Binary: shellquote.Command(a.command)})
	prompt, err := modelcli.OpenPrompt(c.SystemPrompt + "\n\n" + notes)
	if err != nil {
		return nil, fmt.Errorf("write pi prompt: %w", err)
	}
	defer prompt.Close()
	args := []string{"--mode", "rpc", "--session-id", id, "--append-system-prompt", "/dev/fd/3"}
	cmd := exec.Command(a.command[0], slices.Concat(a.command[1:], args)...)
	cmd.Dir = c.Workdir
	cmd.Env = c.ToolHub.AppendEnv(cmd.Environ())
	cmd.ExtraFiles = []*os.File{prompt}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stderr := &output.Tail{Bearer: c.ToolHub.BearerToken}
	cmd.Stderr = stderr
	cmd.WaitDelay = 250 * time.Millisecond
	stdout, out, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd.Stdout = out
	stdin, err := cmd.StdinPipe()
	if err != nil {
		out.Close()
		stdout.Close()
		return nil, err
	}
	err = cmd.Start()
	out.Close()
	if err != nil {
		stdout.Close()
		return nil, errors.New("start pi failed")
	}
	life, cancel := context.WithCancel(ctx)
	s := &session{ctx: life, cancel: cancel, id: id, bearer: c.ToolHub.BearerToken, onCompact: c.OnCompactionDone,
		events: make(chan domain.ModelEvent, 64), wake: make(chan struct{}, 1), done: make(chan struct{})}
	ready := make(chan error, 1)
	go s.run(cmd, stdin, stdout, stderr, ready)
	select {
	case err = <-ready:
	case <-ctx.Done():
		err = ctx.Err()
	case <-time.After(30 * time.Second):
		err = errors.New("pi RPC startup timed out")
	}
	if err != nil {
		_ = s.Close()
		return nil, err
	}
	if c.ResumeToken != "" && (id != c.ResumeToken || s.empty) {
		// --session-id creates a session with the same ID if the file is gone.
		slog.WarnContext(ctx, "Saved Pi session not found; starting a fresh session")
	}
	return s, nil
}

func (s *session) run(cmd *exec.Cmd, stdin io.WriteCloser, stdout *os.File, stderr *output.Tail, ready chan<- error) {
	defer close(s.done)
	defer close(s.events)
	defer stdout.Close()
	exited := make(chan struct{})
	go func() {
		err := cmd.Wait()
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if err != nil {
			slog.WarnContext(s.ctx, "Pi exited", "error", err, "stderr", s.redact(stderr.String()))
		}
		// Detached shells can inherit the pipe. Allow final acknowledgements to drain first.
		_ = stdout.SetReadDeadline(time.Now().Add(time.Second))
		close(exited)
	}()
	go func() {
		<-s.ctx.Done()
		// Pi must stop its shells itself: they run in separate process groups.
		stdin.Close()
		for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL} {
			select {
			case <-exited:
				return
			case <-time.After(time.Second):
				_ = syscall.Kill(-cmd.Process.Pid, sig)
			}
		}
	}()
	go s.write(json.NewEncoder(stdin))

	scan := bufio.NewScanner(stdout)
	scan.Buffer(make([]byte, 64<<10), 16<<20)
	err := errors.New("pi RPC stream closed")
	for scan.Scan() {
		var f frame
		if !f.decode(scan.Bytes()) {
			err = errors.New("invalid pi RPC frame")
			break
		}
		if ready == nil {
			s.handle(f)
		} else if f.Type == "response" && f.Command == "get_session_stats" {
			if !f.Success || f.Data.SessionID != s.id {
				err = errors.New("cannot open pi session")
				break
			}
			s.tokens = f.Data.ContextUsage.Tokens
			s.empty = f.Data.TotalMessages == 0
			ready <- nil
			ready = nil
		}
	}
	if ready != nil {
		ready <- fmt.Errorf("initialize pi: %w", err)
	} else {
		s.emit(domain.ModelEvent{Kind: domain.ModelEventError, Err: err})
	}
	s.cancel()
	<-exited
	s.mu.Lock()
	requested := s.requested
	s.mu.Unlock()
	if requested && s.onCompact != nil {
		s.onCompact()
	}
}
