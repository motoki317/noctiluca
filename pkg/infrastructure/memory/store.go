package memory

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/prompts"
)

type Config struct {
	Path string
}
type store struct {
	dir string
}

func New(ctx context.Context, config Config) (domain.MemoryStore, error) {
	dir, err := filepath.Abs(config.Path)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	s := &store{dir: dir}
	r, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	if err := r.Mkdir("owner", 0700); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, err
	}
	if info, err := r.Lstat("owner"); err != nil {
		return nil, err
	} else if !info.IsDir() {
		return nil, errors.New("memory owner must be a directory")
	}
	if _, err := readRegular(r, "core.md"); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	info, err := r.Lstat(".git")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if info != nil && info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("memory .git must not be a symlink")
	}
	if errors.Is(err, fs.ErrNotExist) {
		if _, err := s.git(ctx, "init", "--quiet"); err != nil {
			return nil, err
		}
		if _, err := s.git(ctx, "add", "--all"); err != nil {
			return nil, err
		}
		if _, err := s.git(ctx, "commit", "--quiet", "--allow-empty", "--message", "Initialize memory"); err != nil {
			return nil, err
		}
	}
	root, err := s.git(ctx, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(string(root)) != dir {
		return nil, errors.New("memory must have its own git repository")
	}
	if _, err := s.git(ctx, "rev-parse", "--quiet", "--verify", "HEAD"); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			return nil, err
		}
		// --only keeps the owner's staged files out of the empty first commit.
		if _, err := s.git(ctx, "commit", "--quiet", "--allow-empty", "--only", "--message", "Initialize memory"); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *store) Dir() string { return s.dir }

func (s *store) HasRemote(ctx context.Context) (bool, error) {
	_, err := s.git(ctx, "config", "--get-regexp", `^remote\..*\.url$`)
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func readRegular(root *os.Root, name string) (string, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("memory %s must be a regular file", name)
	}
	data, err := root.ReadFile(name)
	return string(data), err
}

func isOwnerPath(name string) bool {
	return strings.HasPrefix(name, "owner/") && path.Base(name) != ".git" && fs.ValidPath(name) &&
		!strings.ContainsRune(name, '\\') && !strings.ContainsFunc(name, unicode.IsControl)
}

func (s *store) PromptFiles() ([]prompts.File, error) {
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var names []string
	// A walk that starts at owner would follow it if it became a symlink after startup.
	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case entry.IsDir() && name != "." && name != "owner" && !isOwnerPath(name):
			return fs.SkipDir
		case entry.Type().IsRegular() && isOwnerPath(name):
			names = append(names, name)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	var files []prompts.File
	for _, name := range append(names, "core.md") {
		text, err := readRegular(root, name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if text != "" {
			files = append(files, prompts.File{Name: name, Text: text})
		}
	}
	return files, nil
}

func (s *store) git(ctx context.Context, args ...string) ([]byte, error) {
	options := []string{"-c", "user.name=noctiluca", "-c", "user.email=noctiluca@localhost", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null"}
	cmd := exec.CommandContext(ctx, "git", append(options, args...)...)
	cmd.Dir = s.dir
	for _, env := range os.Environ() {
		if !strings.HasPrefix(env, "GIT_") {
			cmd.Env = append(cmd.Env, env)
		}
	}
	out, err := cmd.Output()
	if err != nil {
		return out, fmt.Errorf("memory git %s failed: %w", args[0], err)
	}
	return out, nil
}
