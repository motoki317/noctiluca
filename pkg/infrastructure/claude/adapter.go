// Claude CLI protocol reference: OpenClaw (MIT), https://github.com/openclaw/openclaw.
// Go reimplementation. Provenance and license notice: THIRD_PARTY_NOTICES.md.

package claude

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/motoki317/noctiluca/pkg/domain"
)

// MinimumVersion is the oldest CLI whose stream protocol was measured.
const MinimumVersion = "2.1.316"

// Measured on CLI 2.1.316 and 2.1.321: the CLI never defers a tool that carries this metadata,
// so its schema survives compaction. A server-level alwaysLoad: false in --mcp-config overrides it.
var AlwaysOfferedToolMeta = map[string]any{"anthropic/alwaysLoad": true}

const subagentInstruction = `Claude Code delegation: use the Agent tool with subagent_type "worker" and run_in_background: true. Do not use forks or other subagent types, because they keep the tools that the worker lacks, such as the send tools and watch.`

// In claude -p, a background nested subagent reports to the main session if it outlasts its spawner.
// https://code.claude.com/docs/en/sub-agents#let-subagents-spawn-their-own-subagents
const workerForegroundRule = "Run subagents with run_in_background: false so their results reach you. A background subagent that outlasts you reports to the main session. To run several at once, call them in one message." +
	" You cannot continue a finished subagent, so start a new foreground subagent with the context it needs."

func systemPrompt(prompt string) string {
	if prompt == "" {
		return subagentInstruction
	}
	return prompt + "\n\n" + subagentInstruction
}

type adapter struct{ executable, model string }

func New(executable, model string) domain.ModelAdapter {
	if executable == "" {
		executable = "claude"
	}
	return &adapter{executable: executable, model: model}
}

func (*adapter) CanCompact() bool { return true }

func childEnv() []string {
	var env []string
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		// Without the API-key and base-URL variables, turns bill to the subscription.
		// CLAUDE_CODE_SIMPLE turns on bare mode, which skips the subscription login and ~/.claude.
		switch key {
		case "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL", "CLAUDECODE", "CLAUDE_CODE_SIMPLE":
			continue
		}
		env = append(env, entry)
	}
	return env
}

func (a *adapter) Open(ctx context.Context, config domain.ModelSessionConfig) (domain.ModelSession, error) {
	versionCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	version := exec.CommandContext(versionCtx, a.executable, "--version")
	version.Env = childEnv()
	version.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	version.WaitDelay = 100 * time.Millisecond
	version.Cancel = func() error {
		err := syscall.Kill(-version.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		return err
	}
	output, err := version.Output()
	if version.Process != nil {
		_ = syscall.Kill(-version.Process.Pid, syscall.SIGKILL)
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("check claude version failed")
	}
	if err := checkVersion(ctx, string(output)); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "noctiluca-claude-")
	if err != nil {
		return nil, fmt.Errorf("create claude config directory: %w", err)
	}
	opened := false
	defer func() {
		if !opened {
			_ = os.RemoveAll(dir)
		}
	}()
	// No --bare: bare mode skips the subscription login and ~/.claude.
	args := []string{"--print", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
		"--include-partial-messages", "--replay-user-messages", "--permission-prompt-tool", "stdio",
		"--permission-mode", "default", "--setting-sources", "user,project,local", "--strict-mcp-config"}
	if a.model != "" {
		args = append(args, "--model", a.model)
	}
	if config.ResumeToken != "" {
		if _, err := uuid.Parse(config.ResumeToken); err != nil {
			slog.WarnContext(ctx, "Claude resume token is not a UUID; starting a fresh session")
			config.ResumeToken = ""
		} else {
			args = append(args, "--resume", config.ResumeToken)
		}
	}
	promptPath := filepath.Join(dir, "prompt.txt")
	if err := os.WriteFile(promptPath, []byte(systemPrompt(config.SystemPrompt)), 0o600); err != nil {
		return nil, fmt.Errorf("write claude prompt: %w", err)
	}
	args = append(args, "--append-system-prompt-file", promptPath)
	// In claude -p, SendMessage can resume a subagent in the background and send its result to the main session.
	// https://code.claude.com/docs/en/sub-agents#resume-subagents
	disallowed := []string{"SendMessage"}
	for _, name := range config.ToolHub.MainSessionTools {
		disallowed = append(disallowed, "mcp__noctiluca__"+name)
	}
	agents, err := json.Marshal(map[string]any{"worker": map[string]any{
		"description":     "Complete a delegated task and return the result to the main session.",
		"prompt":          "Complete the delegated task. Return your findings and any reply draft to the main session. " + workerForegroundRule,
		"disallowedTools": disallowed,
		// Measured on CLI 2.1.330: Agent(run_in_background:true) in disallowedTools removes the whole Agent tool,
		// and a hook "if" field with that rule never fires. So the hook command reads the tool input itself.
		"hooks": map[string][]map[string]any{
			"PreToolUse": {{
				"matcher": "Agent",
				"hooks": []map[string]string{{
					"type":    "command",
					"command": `grep -Eq '"run_in_background" *: *true' || exit 0; echo '` + workerForegroundRule + `' >&2; exit 2`,
				}},
			}},
		},
	}})
	if err != nil {
		return nil, fmt.Errorf("encode claude agents: %w", err)
	}
	args = append(args, "--agents", string(agents))
	servers := map[string]any{}
	if config.ToolHub.URL != "" {
		servers["noctiluca"] = map[string]any{"type": "http", "url": config.ToolHub.URL, "headers": map[string]string{"Authorization": "Bearer " + config.ToolHub.BearerToken}}
		// The hub owns authorization for these tools, including calls from subagents.
		args = append(args, "--allowedTools", "mcp__noctiluca__*")
	}
	data, err := json.Marshal(map[string]any{"mcpServers": servers})
	if err != nil {
		return nil, fmt.Errorf("encode claude MCP config: %w", err)
	}
	path := filepath.Join(dir, "mcp.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return nil, fmt.Errorf("write claude MCP config: %w", err)
	}
	args = append(args, "--mcp-config", path)
	s, err := startSession(ctx, a.executable, args, config, dir)
	if err != nil {
		var exited *initializationExit
		if config.ResumeToken != "" && errors.As(err, &exited) && slices.Contains(exited.messages, "No conversation found with session ID: "+config.ResumeToken) {
			slog.WarnContext(ctx, "Claude conversation is unavailable; starting a fresh session")
			config.ResumeToken = ""
			return a.Open(ctx, config)
		}
		return nil, err
	}
	opened = true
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
	minimum, _ := parseVersion(MinimumVersion)
	if slices.Compare(version[:], minimum[:]) < 0 {
		return fmt.Errorf("claude version must be at least %s", MinimumVersion)
	}
	// A newer version only warns, because the CLI updates itself.
	if version[0] > minimum[0] || version[1] > minimum[1] {
		slog.WarnContext(ctx, "Claude major or minor version exceeds the measured version; verify stream protocol compatibility",
			"version", fields[0], "measured_version", MinimumVersion)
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
