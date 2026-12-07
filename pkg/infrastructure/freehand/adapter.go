// FreeHand CLI (MIT): https://github.com/microsoft/FreeHand.
// See THIRD_PARTY_NOTICES.md.

package freehand

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/motoki317/noctiluca/pkg/domain"
)

const bearerEnv = "NOCTILUCA_HUB_BEARER"

const harnessNotes = "FreeHand harness notes:\n" +
	"- Call noctiluca's tools, such as slack_send and watch, from bash with `%[1]s mcp call noctiluca <tool> -` and pass the JSON arguments in a here-document. `%[1]s mcp tools noctiluca [<tool>]` lists tools and shows one tool's input schema.\n" +
	"- A command that you leave running in the background never reports back to you. Run any command that can outlast the turn with the watch tool, never with nohup or &.\n" +
	"- This harness has no subagents. To delegate a closed task, start `%[1]s -p - < brief.md > answer.md` with watch, and read answer.md when its result arrives. A delegated run has no noctiluca tools and can neither post nor read chat. Put what it needs into the brief.\n" +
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
	quoted := make([]string, len(command))
	for i, arg := range command {
		quoted[i] = arg
		if arg == "" || strings.Trim(arg, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789/_.-") != "" {
			quoted[i] = "'" + strings.ReplaceAll(arg, "'", "'\\''") + "'"
		}
	}
	quotedCommand := strings.Join(quoted, " ")
	prompt := config.SystemPrompt + "\n\n" + fmt.Sprintf(harnessNotes, quotedCommand)
	s := &session{
		prefix: command, args: a.args, workdir: workdir, bearer: config.ToolHub.BearerToken,
		prompt: prompt, promptHash: fmt.Sprintf("%x", sha256.Sum256([]byte(prompt)))[:16], token: config.ResumeToken,
		ready: make(chan struct{}, 1), events: make(chan domain.ModelEvent, 64), done: make(chan struct{}),
	}
	if config.ToolHub.URL != "" {
		// FreeHand waits on a settings lock when registering an MCP server.
		registerCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		cmd, stderr := s.command(registerCtx, "mcp", "add", "noctiluca", "--url", config.ToolHub.URL,
			"--header", "Authorization=Bearer ${"+bearerEnv+"}")
		if err := cmd.Start(); err != nil {
			return nil, fmt.Errorf("start freehand mcp add: %s", s.redact(err.Error()))
		}
		if err := waitCommand(cmd); err != nil {
			return nil, fmt.Errorf("freehand mcp add: %w", errors.Join(registerCtx.Err(), commandError(err, stderr)))
		}
	}
	s.ctx, s.cancel = context.WithCancel(ctx)
	go s.loop()
	return s, nil
}
