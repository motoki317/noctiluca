// Codex app-server protocol (Apache-2.0): https://github.com/openai/codex.
// Independent Go implementation. See THIRD_PARTY_NOTICES.md.

package codex

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/util/modelcli"
	"github.com/motoki317/noctiluca/pkg/util/output"
	"github.com/motoki317/noctiluca/prompts"
)

var CLI = modelcli.CLI{
	// Codex's sandbox blocks the network, and so the tool hub.
	Command: []string{"codex", "app-server", "-c", "approval_policy=never", "-c", "sandbox_mode=danger-full-access"},
	BinDir:  ".local/bin",
	Install: "curl -fsSL https://chatgpt.com/codex/install.sh | CODEX_NON_INTERACTIVE=1 sh",
}

type adapter struct {
	command  []string
	daybreak bool
}

func New(command []string, daybreak bool) domain.ModelAdapter { return &adapter{command, daybreak} }
func (*adapter) CanCompact() bool                             { return true }

func (a *adapter) Open(ctx context.Context, c domain.ModelSessionConfig) (domain.ModelSession, error) {
	dir, err := filepath.Abs(c.Workdir)
	if err != nil {
		return nil, err
	}
	c.Workdir = dir
	var stderr output.Tail
	s, err := startSession(ctx, a, c, &stderr)
	if err != nil {
		return nil, err
	}
	timeout := time.AfterFunc(30*time.Second, s.cancel)
	err = s.open(c)
	if !timeout.Stop() && err == nil {
		err = context.DeadlineExceeded
	}
	if err != nil {
		close(s.done)
		s.cancel()
		s.stdin.Close()
		<-s.exited
		stderr.WarnStartup(ctx, "codex")
		if errors.Is(err, errExited) || errors.Is(err, syscall.EPIPE) {
			err = fmt.Errorf("%w; check noctiluca's log, then `codex login status`", err)
		}
		return nil, err
	}
	go s.run()
	return s, nil
}

func (s *session) open(c domain.ModelSessionConfig) error {
	init := object{"clientInfo": object{"name": "noctiluca", "version": "0"}, "capabilities": object{"experimentalApi": true}}
	if err := s.call("initialize", init, nil); err != nil {
		return fmt.Errorf("initialize codex app-server: %w", err)
	}
	if err := s.write(object{"method": "initialized"}); err != nil {
		return err
	}
	prompt := c.SystemPrompt + "\n\n" + prompts.Render("codex", nil)
	s.hash = fmt.Sprintf("%x", sha256.Sum256([]byte(prompt)))[:16]
	id, previous, _ := strings.Cut(c.ResumeToken, ":")
	var result struct{ Thread struct{ ID string } }
	if _, err := uuid.Parse(id); err == nil {
		// Codex otherwise restores these settings from the rollout over the command's -c values.
		var settings struct{ Config object }
		if err := s.call("config/read", object{"cwd": c.Workdir}, &settings); err != nil {
			return err
		}
		config := object{}
		for _, key := range []string{"model", "model_reasoning_effort", "approval_policy", "sandbox_mode"} {
			if v := settings.Config[key]; v != nil {
				config[key] = v
			}
		}
		s.thread = id
		err := s.call("thread/resume", object{"threadId": id, "excludeTurns": true, "cwd": c.Workdir, "config": config, "developerInstructions": prompt}, &result)
		var rpc *rpcError
		if errors.As(err, &rpc) && rpc.Code == -32600 && strings.Contains(rpc.Message, "no rollout found") {
			slog.WarnContext(s.ctx, "Saved Codex thread not found; starting a fresh session")
			s.thread = ""
		} else if err != nil {
			return fmt.Errorf("resume codex thread: %w", err)
		}
	}
	if s.thread == "" {
		if err := s.call("thread/start", object{"cwd": c.Workdir, "developerInstructions": prompt}, &result); err != nil {
			return fmt.Errorf("start codex thread: %w", err)
		}
	}
	if result.Thread.ID == "" {
		return errors.New("codex returned no thread id")
	}
	if s.thread != "" && previous != s.hash {
		// A resumed thread still sees its original developer message.
		message := object{"type": "message", "role": "developer", "content": []object{{"type": "input_text", "text": prompt}}}
		err := s.call("thread/inject_items", object{"threadId": result.Thread.ID, "items": []object{message}}, nil)
		if err != nil {
			return fmt.Errorf("refresh codex instructions: %w", err)
		}
	}
	s.thread = result.Thread.ID
	return nil
}
