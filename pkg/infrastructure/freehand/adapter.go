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
	"github.com/motoki317/noctiluca/pkg/util/shellquote"
)

const harnessNotes = "FreeHand harness notes:\n" +
	"- Use bash for the noctiluca CLI described above.\n" +
	"- A command that you leave running in the background never reports back to you. Run any command that can outlast the turn with the watch tool, never with nohup or &.\n" +
	"- This harness has no subagents. To delegate a closed task, start `%s -p - < brief.md > answer.md` with watch, and read answer.md when its result arrives. The delegated run can use noctiluca read tools. Include the CLI path and read-only instructions in its brief.\n" +
	"- A message that arrives while you work reaches you in your next turn.\n" +
	"- You manage your own context in transcript.json. Prune it at a break, when nothing you started is half-done and every reply you owe is posted. Keep these instructions in the transcript."

type adapter struct {
	command []string
	args    []string
}

func New(command []string, model, effort string) domain.ModelAdapter {
	var args []string
	if model != "" {
		args = append(args, "--model", model)
	}
	if effort != "" {
		args = append(args, "--effort", effort)
	}
	return &adapter{command: command, args: append(args, "-p", "-", "--json")}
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
	prompt := config.SystemPrompt + "\n\n" + fmt.Sprintf(harnessNotes, shellquote.Command(command))
	s := &session{
		prefix: command, args: a.args, workdir: workdir, hub: config.ToolHub,
		prompt: prompt, promptHash: fmt.Sprintf("%x", sha256.Sum256([]byte(prompt)))[:16], token: config.ResumeToken,
		ready: make(chan struct{}, 1), events: make(chan domain.ModelEvent, 64), done: make(chan struct{}),
	}
	s.ctx, s.cancel = context.WithCancel(ctx)
	go s.loop()
	return s, nil
}
