package claude

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/util/modelcli"
	"github.com/motoki317/noctiluca/pkg/util/output"
	"github.com/motoki317/noctiluca/prompts"
)

const minimumVersion = "2.1.316"

var subagentNotes = prompts.Render("claude", nil)

var CLI = modelcli.CLI{
	Command: []string{"claude"},
	BinDir:  ".local/bin",
	Install: "curl -fsSL https://claude.ai/install.sh | bash",
}

type adapter struct {
	command []string
}

func New(command []string) domain.ModelAdapter {
	return &adapter{command: command}
}

func (*adapter) CanCompact() bool { return true }

func credentials(hub domain.MCPEndpoint) []string {
	return []string{hub.BearerToken, os.Getenv("CLAUDE_CODE_OAUTH_TOKEN"), os.Getenv("ANTHROPIC_API_KEY"), os.Getenv("ANTHROPIC_AUTH_TOKEN")}
}

func childEnv(hub domain.MCPEndpoint) []string {
	return hub.AppendEnv(slices.DeleteFunc(os.Environ(), func(entry string) bool {
		return strings.HasPrefix(entry, "CLAUDECODE=")
	}))
}

func (e *initializationExit) missing(token string) bool {
	return e != nil && token != "" && slices.Contains(e.messages, "No conversation found with session ID: "+token)
}

func (a *adapter) Open(ctx context.Context, config domain.ModelSessionConfig) (domain.ModelSession, error) {
	versionCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	version := exec.CommandContext(versionCtx, a.command[0], slices.Concat(a.command[1:], []string{"--version"})...)
	version.Env = childEnv(config.ToolHub)
	version.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	version.WaitDelay = 100 * time.Millisecond
	version.Cancel = func() error {
		err := syscall.Kill(-version.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		return err
	}
	var stderr output.Tail
	stderr.CaptureStderr(version, credentials(config.ToolHub)...)
	versionText, err := version.Output()
	if version.Process != nil {
		_ = syscall.Kill(-version.Process.Pid, syscall.SIGKILL)
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		stderr.WarnStartup(ctx, "claude")
		return nil, errors.New("check claude version failed; check noctiluca's log")
	}
	if err := checkVersion(ctx, string(versionText)); err != nil {
		return nil, err
	}
	args := []string{"--print", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
		"--include-partial-messages", "--replay-user-messages", "--permission-prompt-tool", "stdio"}
	if config.ResumeToken != "" {
		if _, err := uuid.Parse(config.ResumeToken); err != nil {
			slog.WarnContext(ctx, "Claude resume token is not a UUID; starting a fresh session")
			config.ResumeToken = ""
		} else {
			args = append(args, "--resume", config.ResumeToken)
		}
	}
	args = append(args, "--append-subagent-system-prompt", subagentNotes)
	s, err := startSession(ctx, a.command[0], slices.Concat(a.command[1:], args), config)
	if err != nil {
		var exited *initializationExit
		if errors.As(err, &exited) && exited.missing(config.ResumeToken) {
			slog.WarnContext(ctx, "Claude conversation is unavailable; starting a fresh session")
			config.ResumeToken = ""
			return a.Open(ctx, config)
		}
		return nil, err
	}
	return s, nil
}

func checkVersion(ctx context.Context, output string) error {
	fields := strings.Fields(output)
	if len(fields) == 0 {
		return errors.New("claude returned no version")
	}
	version, err := parseVersion(fields[0])
	if err != nil {
		return err
	}
	minimum, _ := parseVersion(minimumVersion)
	if slices.Compare(version[:], minimum[:]) < 0 {
		return fmt.Errorf("claude version must be at least %s", minimumVersion)
	}
	// A newer version only warns, because the CLI updates itself.
	if version[0] > minimum[0] || version[1] > minimum[1] {
		slog.WarnContext(ctx, "Claude major or minor version exceeds the measured version; verify stream protocol compatibility",
			"version", fields[0], "measured_version", minimumVersion)
	}
	return nil
}

func parseVersion(value string) ([3]uint64, error) {
	var version [3]uint64
	parts := strings.Split(value, ".")
	if len(parts) != len(version) {
		return version, errors.New("cannot parse claude version: expected major.minor.patch")
	}
	for i, part := range parts {
		n, err := strconv.ParseUint(part, 10, 64)
		if err != nil {
			return version, errors.New("cannot parse claude version: expected numeric components")
		}
		version[i] = n
	}
	return version, nil
}
