// FreeHand CLI (MIT): https://github.com/microsoft/FreeHand.
// See THIRD_PARTY_NOTICES.md.

package freehand

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/util/modelcli"
	"github.com/motoki317/noctiluca/pkg/util/shellquote"
	"github.com/motoki317/noctiluca/prompts"
)

var CLI = modelcli.CLI{
	Command: []string{"freehand"},
	BinDir:  ".local/bin",
	Install: "curl -fsSL https://raw.githubusercontent.com/microsoft/FreeHand/main/install.sh | UV_NO_MODIFY_PATH=1 sh",
}

type adapter struct {
	command []string
}

func New(command []string) domain.ModelAdapter {
	return &adapter{command: command}
}

func (*adapter) CanCompact() bool { return false }

func (a *adapter) Open(ctx context.Context, config domain.ModelSessionConfig) (domain.ModelSession, error) {
	workdir, err := filepath.Abs(config.Workdir)
	if err != nil {
		return nil, fmt.Errorf("resolve freehand workdir: %w", err)
	}
	path, err := exec.LookPath(a.command[0])
	if err != nil {
		return nil, fmt.Errorf("find freehand executable: %w", err)
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve freehand executable: %w", err)
	}
	command := slices.Clone(a.command)
	command[0] = path
	prompt := config.SystemPrompt + "\n\n" + prompts.Render("freehand", prompts.Command{Binary: shellquote.Command(command)})
	s := &session{
		prefix: command, workdir: workdir, hub: config.ToolHub,
		prompt: prompt, promptHash: fmt.Sprintf("%x", sha256.Sum256([]byte(prompt)))[:16], token: config.ResumeToken,
		ready: make(chan struct{}, 1), events: make(chan domain.ModelEvent, 64), done: make(chan struct{}),
	}
	s.ctx, s.cancel = context.WithCancel(ctx)
	go s.loop()
	return s, nil
}
