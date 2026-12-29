package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/motoki317/noctiluca/pkg/infrastructure/agy"
	"github.com/motoki317/noctiluca/pkg/infrastructure/claude"
	"github.com/motoki317/noctiluca/pkg/infrastructure/codex"
	"github.com/motoki317/noctiluca/pkg/infrastructure/freehand"
	"github.com/motoki317/noctiluca/pkg/infrastructure/opencode"
	"github.com/motoki317/noctiluca/pkg/infrastructure/pi"
	"github.com/motoki317/noctiluca/pkg/util/modelcli"
)

var modelCLIs = map[string]modelcli.CLI{
	"claude":   claude.CLI,
	"codex":    codex.CLI,
	"freehand": freehand.CLI,
	"agy":      agy.CLI,
	"opencode": opencode.CLI,
	"pi":       pi.CLI,
}

func modelCLIOnPath(modelType string) (modelcli.CLI, error) {
	cli := modelCLIs[modelType]
	home, err := os.UserHomeDir()
	if err != nil {
		return cli, err
	}
	dir := filepath.Join(home, cli.BinDir)
	path := filepath.SplitList(os.Getenv("PATH"))
	if !slices.Contains(path, dir) {
		err = os.Setenv("PATH", strings.Join(append(path, dir), string(os.PathListSeparator)))
	}
	return cli, err
}

func ensureModelCLI(ctx context.Context, config Config) error {
	m := config.Model
	cli, err := modelCLIOnPath(m.Type)
	if err != nil {
		return err
	}
	name := m.Command[0]
	install := name == cli.Command[0]
	if m.AutoInstall != nil {
		install = *m.AutoInstall
	}
	if install {
		_, err := exec.LookPath(cli.Command[0])
		if errors.Is(err, exec.ErrNotFound) {
			_, err = installModelCLI(ctx, cli)
		}
		if err != nil {
			return err
		}
	}
	// A relative path resolves against the workdir, so only the adapter can check it.
	if _, err := exec.LookPath(name); err != nil && filepath.Base(name) == name {
		if name == cli.Command[0] {
			return fmt.Errorf("%s not installed; run by hand: %s", name, cli.Install)
		}
		return fmt.Errorf("model.command %q is not installed or executable; install it or change model.command", name)
	}
	return nil
}

func installModelCLI(ctx context.Context, cli modelcli.CLI) (string, error) {
	slog.InfoContext(ctx, "Installing model CLI", "command", cli.Install)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", "-o", "pipefail", "-c", cli.Install)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	err := cmd.Run()
	var path string
	if err == nil {
		path, err = exec.LookPath(cli.Command[0])
	}
	if err != nil {
		return "", fmt.Errorf("install %s: %w; run by hand: %s", cli.Command[0], err, cli.Install)
	}
	return path, nil
}
