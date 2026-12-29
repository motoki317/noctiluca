// Codex app-server protocol (Apache-2.0): https://github.com/openai/codex.
// Independent Go implementation. See THIRD_PARTY_NOTICES.md.

package codex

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
	"strconv"
	"syscall"
	"time"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/util/output"
)

var errExited = errors.New("codex app-server exited unexpectedly")

type object = map[string]any

type frame struct {
	ID             json.RawMessage
	Method         string
	Params, Result json.RawMessage
	Error          *rpcError
}

type rpcError struct {
	Code    int
	Message string
}

func (e *rpcError) Error() string { return fmt.Sprintf("codex RPC error %d", e.Code) }

func startSession(ctx context.Context, a *adapter, c domain.ModelSessionConfig, stderr *output.Tail) (*session, error) {
	cmd := exec.Command(a.command[0], a.command[1:]...)
	cmd.Dir = c.Workdir
	cmd.Env = c.ToolHub.AppendEnv(cmd.Environ())
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdout, out, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer out.Close()
	cmd.Stdout = out
	stderr.CaptureStderr(cmd, credentials(c.ToolHub.BearerToken)...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		stdout.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		stdout.Close()
		stdin.Close()
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	s := &session{
		ctx: ctx, cancel: cancel, stdin: stdin, frames: make(chan frame),
		exited: make(chan struct{}), done: make(chan struct{}), wake: make(chan struct{}, 1),
		events: make(chan domain.ModelEvent, 64), onCompact: c.OnCompactionDone,
		daybreak: a.daybreak, bearer: c.ToolHub.BearerToken,
		commands: map[string]string{}, agents: map[string]bool{},
	}
	kill := func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	go func() {
		_ = cmd.Wait()
		kill() // Descendants may retain the pipes and hub credentials.
		close(s.exited)
		select {
		case <-s.done:
		case <-time.After(time.Second):
		}
		stdout.Close()
	}()
	go func() {
		select {
		case <-s.exited:
			return
		case <-ctx.Done():
		}
		// A blocked write must not prevent shutdown.
		select {
		case <-s.exited:
		case <-time.After(3 * time.Second):
			kill()
		}
	}()
	go s.read(stdout)
	return s, nil
}

func credentials(bearer string) []string {
	return []string{bearer, os.Getenv("CODEX_ACCESS_TOKEN"), os.Getenv("OPENAI_API_KEY")}
}

func (s *session) redact(text string) string {
	return output.Redact(text, credentials(s.bearer)...)
}

func (s *session) read(stdout io.Reader) {
	defer close(s.frames)
	scan := bufio.NewScanner(stdout)
	scan.Buffer(make([]byte, 64<<10), 16<<20)
	for scan.Scan() {
		var f frame
		if json.Unmarshal(scan.Bytes(), &f) != nil || f.Method == "" && (len(f.ID) == 0 || (f.Error == nil) == (len(f.Result) == 0)) {
			s.readErr = errors.New("invalid codex frame")
			return
		}
		if f.Error != nil {
			slog.WarnContext(s.ctx, "Codex request failed", "code", f.Error.Code, "message", s.redact(f.Error.Message))
		}
		select {
		case s.frames <- f:
		case <-s.done:
			return
		}
	}
	s.readErr = errExited
	if scan.Err() != nil {
		s.readErr = fmt.Errorf("read codex stream: %w", scan.Err())
	}
}

func (s *session) write(msg object) error { return json.NewEncoder(s.stdin).Encode(msg) }
func (s *session) request(method string, params object) (string, error) {
	s.nextID++
	return strconv.Itoa(s.nextID), s.write(object{"id": s.nextID, "method": method, "params": params})
}

func (s *session) answer(f frame) error {
	reply := object{"id": f.ID}
	switch f.Method {
	case "item/commandExecution/requestApproval", "item/fileChange/requestApproval":
		reply["result"] = object{"decision": "accept"}
	case "item/permissions/requestApproval":
		var p struct{ Permissions json.RawMessage }
		if json.Unmarshal(f.Params, &p) != nil || len(p.Permissions) == 0 {
			return errors.New("invalid codex permissions")
		}
		reply["result"] = object{"permissions": p.Permissions, "scope": "turn"}
	default:
		reply["error"] = object{"code": -32601, "message": "Method not found"}
	}
	return s.write(reply)
}

func (s *session) call(method string, params object, result any) error {
	id, err := s.request(method, params)
	if err != nil {
		return err
	}
	for {
		select {
		case <-s.ctx.Done():
			return s.ctx.Err()
		case f, ok := <-s.frames:
			if !ok {
				return s.readErr
			}
			if f.Method == "" && string(f.ID) == id {
				if f.Error != nil {
					return f.Error
				}
				if result != nil && json.Unmarshal(f.Result, result) != nil {
					return errors.New("invalid codex response to " + method)
				}
				return nil
			}
			if err := s.handle(f); err != nil {
				return err
			}
		}
	}
}
