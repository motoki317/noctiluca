// OpenCode HTTP protocol (MIT): https://github.com/anomalyco/opencode.
// See THIRD_PARTY_NOTICES.md.
package opencode

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"syscall"
	"time"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/util/modelcli"
	"github.com/motoki317/noctiluca/pkg/util/output"
	"github.com/motoki317/noctiluca/prompts"
)

var CLI = modelcli.CLI{
	Command: []string{"opencode", "serve"},
	BinDir:  ".opencode/bin",
	Install: "curl -fsSL https://opencode.ai/v2/install | bash -s -- --no-modify-path",
}

type adapter struct {
	command []string
	name    string
}

func New(command []string, name string) domain.ModelAdapter { return &adapter{command, name} }
func (*adapter) CanCompact() bool                           { return true }

func (a *adapter) Open(parent context.Context, c domain.ModelSessionConfig) (domain.ModelSession, error) {
	ctx, cancel := context.WithCancel(parent)
	s := &session{
		ctx: ctx, cancel: cancel,
		wake: make(chan struct{}, 1), done: make(chan struct{}), events: make(chan domain.ModelEvent, 64),
		server: server{password: rand.Text(), bearer: c.ToolHub.BearerToken, workdir: c.Workdir},
		jobs:   make(map[string]bool), onCompact: c.OnCompactionDone,
	}
	initCtx, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	abort := context.AfterFunc(initCtx, cancel)
	var stream *bufio.Scanner
	var stderr output.Tail
	err := s.start(ctx, a.command, c, &stderr)
	if err == nil {
		stream, err = s.open(initCtx, c.ResumeToken, a.name)
	}
	if !abort() && err == nil {
		err = initCtx.Err()
	}
	if err != nil {
		cancel()
		if s.exited != nil {
			<-s.exited
			stderr.WarnStartup(parent, "opencode")
			err = fmt.Errorf("%w; check noctiluca's log", err)
		}
		return nil, err
	}
	go s.run(stream)
	return s, nil
}

func configContent() (string, error) {
	cfg := map[string]json.RawMessage{}
	if raw := os.Getenv("OPENCODE_CONFIG_CONTENT"); raw != "" {
		if json.Unmarshal([]byte(raw), &cfg) != nil || cfg == nil {
			return "", errors.New("OPENCODE_CONFIG_CONTENT must be a JSON object")
		}
	}
	var instructions []string
	if raw := cfg["instructions"]; raw != nil && json.Unmarshal(raw, &instructions) != nil {
		return "", errors.New("OPENCODE_CONFIG_CONTENT instructions must be a list of strings")
	}
	cfg["instructions"], _ = json.Marshal(append(instructions, "/dev/fd/3"))
	data, err := json.Marshal(cfg)
	return string(data), err
}

func (s *server) start(ctx context.Context, command []string, c domain.ModelSessionConfig, stderr *output.Tail) error {
	content, err := configContent()
	if err != nil {
		return err
	}
	prompt, err := modelcli.OpenPrompt(c.SystemPrompt + "\n\n" + prompts.Render("opencode", nil))
	if err != nil {
		return fmt.Errorf("write opencode prompt: %w", err)
	}
	defer prompt.Close()
	cmd := exec.CommandContext(ctx, command[0], slices.Concat(command[1:], []string{"--stdio"})...)
	cmd.Dir = c.Workdir
	cmd.Env = append(c.ToolHub.AppendEnv(cmd.Environ()),
		"OPENCODE_CONFIG_CONTENT="+content, "OPENCODE_PASSWORD="+s.password)
	cmd.ExtraFiles = []*os.File{prompt}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdout, out, err := os.Pipe()
	if err != nil {
		return err
	}
	defer out.Close()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		stdout.Close()
		return err
	}
	cmd.Stdout = out
	cmd.Cancel = stdin.Close
	cmd.WaitDelay = 2 * time.Second
	stderr.CaptureStderr(cmd, s.credentials()...)
	if err := cmd.Start(); err != nil {
		stdout.Close()
		stdin.Close()
		return errors.New("start opencode failed")
	}
	s.exited = make(chan struct{})
	go func() {
		_ = cmd.Wait()
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		stdout.Close()
		close(s.exited)
	}()

	var greeting struct{ URL string }
	if err := json.NewDecoder(io.LimitReader(stdout, 4096)).Decode(&greeting); err != nil {
		return errors.New("opencode did not announce its server")
	}
	go func() { _, _ = io.Copy(io.Discard, stdout) }()
	u, err := url.Parse(greeting.URL)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.User != nil {
		return errors.New("expected a local opencode server")
	}
	s.url = "http://" + u.Host + "/api/"
	return nil
}
