package agy

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/motoki317/noctiluca/pkg/domain"
)

//go:embed worker.md
var workerFile []byte

const harnessNotes = `agy harness notes:
- To delegate, call invoke_subagent with TypeName "worker". It returns at once, and the worker's result wakes you when the worker finishes, so never wait or poll for it. The worker returns its findings and any reply draft to you. Post them yourself.
- Do not start /swarm, /teamwork, /boost, or run_workflow. They spend the subscription quota at scale.
- Run any command that can outlast the turn with noctiluca's watch tool, not as an agy background or daemon task.
- For later work, use noctiluca's watch and wake_at, not /schedule, whose timers end when agy exits.`

type adapter struct {
	command []string
	model   string
}

func New(command []string, model string) domain.ModelAdapter { return &adapter{command, model} }

func (*adapter) CanCompact() bool { return true }

func (a *adapter) Open(ctx context.Context, c domain.ModelSessionConfig) (session domain.ModelSession, err error) {
	openCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	tempDir, err := filepath.Abs(os.TempDir())
	if err != nil {
		return nil, fmt.Errorf("resolve temporary directory: %w", err)
	}
	workerDir, err := os.MkdirTemp(tempDir, "noctiluca-agy-")
	if err != nil {
		return nil, fmt.Errorf("create worker directory: %w", err)
	}
	defer func() {
		if err != nil {
			removeWorkerDir(ctx, workerDir)
		}
	}()
	agentsDir := filepath.Join(workerDir, ".agents", "agents")
	if err := os.MkdirAll(agentsDir, 0700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(agentsDir, "worker.md"), workerFile, 0600); err != nil {
		return nil, err
	}
	args := []string{"--process-per-session", "--add-dir", workerDir}
	w, err := spawn(ctx, a.command, args, c.Workdir, c.ToolHub.BearerToken)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(openCtx, w.cancel)
	id, err := a.open(openCtx, w, c)
	if !stop() && err == nil {
		err = openCtx.Err()
	}
	if err != nil {
		close(w.closeSent)
		w.cancel()
		<-w.done
		return nil, err
	}
	return newSession(ctx, w, id, workerDir, c.OnCompactionDone), nil
}

func removeWorkerDir(ctx context.Context, dir string) {
	if err := os.RemoveAll(dir); err != nil {
		slog.WarnContext(ctx, "Cannot remove agy worker directory", "error", err)
	}
}

func (a *adapter) open(ctx context.Context, w *wire, c domain.ModelSessionConfig) (string, error) {
	var init initializeResult
	if err := w.call(ctx, "initialize", object{"protocolVersion": 1, "clientCapabilities": object{}}, &init); err != nil {
		return "", fmt.Errorf("initialize %q: command must start an ACP server (agy acp): %w", a.command, err)
	}
	if err := init.check(ctx); err != nil {
		return "", err
	}
	servers := []object{}
	if c.ToolHub.URL != "" {
		servers = append(servers, object{"type": "http", "name": "noctiluca", "url": c.ToolHub.URL,
			"headers": []object{{"name": "Authorization", "value": "Bearer " + c.ToolHub.BearerToken}}})
	}
	params := object{"cwd": c.Workdir, "mcpServers": servers, "_meta": object{"antigravity": object{"systemPrompt": object{"append": c.SystemPrompt + "\n\n" + harnessNotes}}}}
	id := c.ResumeToken
	if _, err := uuid.Parse(id); err != nil {
		id = ""
	}
	if id != "" {
		params["sessionId"] = id
		if resumeErr := w.call(ctx, "session/resume", params, nil); resumeErr != nil {
			if err := w.call(ctx, "session/load", params, nil); err != nil {
				var rpc *rpcError
				if !errors.As(err, &rpc) || rpc.Code != -32002 {
					return "", fmt.Errorf("resume session: %w; load session: %w", resumeErr, err)
				}
				slog.WarnContext(ctx, "Saved agy session not found; starting a fresh session")
				id = ""
			}
		}
	}
	if id == "" {
		delete(params, "sessionId")
		var res struct {
			SessionID string
			Meta      struct {
				Antigravity struct{ Tier struct{ Name string } }
			} `json:"_meta"`
		}
		if err := w.call(ctx, "session/new", params, &res); err != nil {
			return "", fmt.Errorf("new session: %w", err)
		}
		if res.SessionID == "" {
			return "", errors.New("agy returned no sessionId")
		}
		id = res.SessionID
		if tier := res.Meta.Antigravity.Tier.Name; tier != "" {
			slog.InfoContext(ctx, "Opened agy session", "tier", tier)
		}
	}
	if a.model != "" {
		if err := w.call(ctx, "session/set_model", object{"sessionId": id, "modelId": a.model}, nil); err != nil {
			return "", fmt.Errorf("set model: %w", err)
		}
	}
	return id, nil
}

type initializeResult struct {
	ProtocolVersion   int
	AgentInfo         struct{ Version string }
	AgentCapabilities struct {
		MCPCapabilities     struct{ HTTP bool }
		SessionCapabilities struct{ Resume *struct{} }
		Meta                struct {
			Antigravity struct{ SystemPrompt struct{ Append bool } }
		} `json:"_meta"`
	}
}

func (r initializeResult) check(ctx context.Context) error {
	minimum := [3]uint64{1, 5, 25}
	p := strings.Split(r.AgentInfo.Version, ".")
	if len(p) != 3 {
		return fmt.Errorf("invalid agy agentInfo.version %q; run agy update", r.AgentInfo.Version)
	}
	var v [3]uint64
	for i, s := range p {
		n, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			return fmt.Errorf("invalid agy agentInfo.version %q; run agy update", r.AgentInfo.Version)
		}
		v[i] = n
	}
	if slices.Compare(v[:], minimum[:]) < 0 {
		return fmt.Errorf("agy version %s must be at least %d.%d.%d; run agy update", r.AgentInfo.Version, minimum[0], minimum[1], minimum[2])
	}
	if slices.Compare(v[:2], minimum[:2]) > 0 {
		slog.WarnContext(ctx, "Verify ACP compatibility with newer agy version", "version", r.AgentInfo.Version, "measured_version", fmt.Sprintf("%d.%d.%d", minimum[0], minimum[1], minimum[2]))
	}
	switch {
	case r.ProtocolVersion != 1:
		return errors.New("agy requires ACP protocol version 1")
	case !r.AgentCapabilities.MCPCapabilities.HTTP:
		return errors.New("agy lacks HTTP MCP support")
	case r.AgentCapabilities.SessionCapabilities.Resume == nil:
		return errors.New("agy lacks session/resume support")
	case !r.AgentCapabilities.Meta.Antigravity.SystemPrompt.Append:
		return errors.New("agy lacks systemPrompt.append support")
	}
	return nil
}
