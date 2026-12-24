package memory_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/memory"
	"github.com/motoki317/noctiluca/prompts"
	"github.com/stretchr/testify/require"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=Test", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	for _, env := range os.Environ() {
		if !strings.HasPrefix(env, "GIT_") {
			cmd.Env = append(cmd.Env, env)
		}
	}
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	return string(out)
}
func setup(t *testing.T) (domain.MemoryStore, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "memory")
	s, err := memory.New(t.Context(), memory.Config{Path: dir})
	require.NoError(t, err)
	return s, dir
}

func TestGitIgnoresInheritedEnvironment(t *testing.T) {
	_, decoy := setup(t)
	config := filepath.Join(decoy, ".git", "config")
	before, err := os.ReadFile(config)
	require.NoError(t, err)
	t.Setenv("GIT_DIR", filepath.Join(decoy, ".git"))
	t.Setenv("GIT_WORK_TREE", decoy)
	t.Setenv("GIT_COMMON_DIR", filepath.Join(decoy, ".git"))
	t.Setenv("GIT_INDEX_FILE", filepath.Join(decoy, ".git", "index"))

	_, dir := setup(t)
	require.DirExists(t, filepath.Join(dir, ".git"))
	after, err := os.ReadFile(config)
	require.NoError(t, err)
	require.Equal(t, before, after)
}

func TestHasRemote(t *testing.T) {
	s, dir := setup(t)
	hasRemote, err := s.HasRemote(t.Context())
	require.NoError(t, err)
	require.False(t, hasRemote)
	git(t, dir, "remote", "add", "backup", t.TempDir())
	hasRemote, err = s.HasRemote(t.Context())
	require.NoError(t, err)
	require.True(t, hasRemote)
}

func TestHasRemoteWithoutURL(t *testing.T) {
	s, dir := setup(t)
	git(t, dir, "config", "remote.backup.prune", "true")
	hasRemote, err := s.HasRemote(t.Context())
	require.NoError(t, err)
	require.False(t, hasRemote)
}

func TestInitEmptyMemory(t *testing.T) {
	dir := t.TempDir()
	_, err := memory.New(t.Context(), memory.Config{Path: dir})
	require.NoError(t, err)
	require.Equal(t, "Initialize memory\n", git(t, dir, "log", "--format=%s"))
	require.Empty(t, git(t, dir, "ls-tree", "--name-only", "HEAD"))
}

func write(t *testing.T, dir, name, text string) {
	t.Helper()
	path := filepath.Join(dir, name)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
	require.NoError(t, os.WriteFile(path, []byte(text), 0600))
}

func TestPromptFiles(t *testing.T) {
	s, dir := setup(t)
	outside := filepath.Join(t.TempDir(), "outside.md")
	require.NoError(t, os.WriteFile(outside, []byte("outside"), 0600))
	write(t, dir, "core.md", "core")
	write(t, dir, "owner/persona.md", "persona")
	write(t, dir, "owner/deep/rules.md", "rules")
	write(t, dir, "owner/empty.md", "")
	want := []prompts.File{{Name: "owner/deep/rules.md", Text: "rules"}, {Name: "owner/persona.md", Text: "persona"}, {Name: "core.md", Text: "core"}}
	for _, name := range []string{"topics/fact.md", "owner/.git/config", "owner/deep/.git/config", "owner/a\nb", "owner/a\tb", "owner/a\x7fb", "owner/a\u0085b", "owner/a\\b", "owner/c\nd/e.md"} {
		write(t, dir, name, "unexpected")
	}
	require.NoError(t, os.Symlink("../core.md", filepath.Join(dir, "owner/link.md")))
	require.NoError(t, os.Symlink("../topics", filepath.Join(dir, "owner/topics")))
	require.NoError(t, os.Symlink(outside, filepath.Join(dir, "owner/outside.md")))
	files, err := s.PromptFiles()
	require.NoError(t, err)
	require.Equal(t, want, files)

	require.NoError(t, os.Rename(filepath.Join(dir, "owner"), filepath.Join(dir, "moved")))
	require.NoError(t, os.Symlink("moved", filepath.Join(dir, "owner")))
	files, err = s.PromptFiles()
	require.NoError(t, err)
	require.Equal(t, want[2:], files)

	require.NoError(t, os.Remove(filepath.Join(dir, "core.md")))
	require.NoError(t, os.Symlink(outside, filepath.Join(dir, "core.md")))
	_, err = s.PromptFiles()
	require.ErrorContains(t, err, "core.md must be a regular file")
}

func TestStartupRejectsUnsafePaths(t *testing.T) {
	for _, name := range []string{"owner", "core.md", ".git"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.Mkdir(filepath.Join(dir, "target"), 0700))
			require.NoError(t, os.Symlink("target", filepath.Join(dir, name)))
			_, err := memory.New(t.Context(), memory.Config{Path: dir})
			require.ErrorContains(t, err, "memory "+name+" must")
		})
	}
}

func TestInitExistingFilesAndReopen(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "--quiet")
	root := filepath.Join(dir, "memory")
	write(t, root, "owner/persona.md", "persona\n日本語 [x]\n")
	write(t, root, "outside.txt", "included")
	write(t, root, ".gitignore", "secret.txt\n")
	write(t, root, "secret.txt", "ignored")
	_, err := memory.New(t.Context(), memory.Config{Path: root})
	require.NoError(t, err)
	require.Equal(t, root+"\n", git(t, root, "rev-parse", "--show-toplevel"))
	require.Equal(t, ".gitignore\noutside.txt\nowner/persona.md\n", git(t, root, "ls-tree", "-r", "--name-only", "HEAD"))
	write(t, root, "topics/untracked.md", "untracked")
	_, err = memory.New(t.Context(), memory.Config{Path: root})
	require.NoError(t, err)
	require.Equal(t, "?? topics/untracked.md\n", git(t, root, "status", "--porcelain", "--untracked-files=all"))
}

func TestUnbornRepositoryPreservesStagedFiles(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "--quiet")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "core.md"), []byte("staged"), 0600))
	git(t, dir, "add", "core.md")
	_, err := memory.New(t.Context(), memory.Config{Path: dir})
	require.NoError(t, err)
	require.Empty(t, git(t, dir, "ls-tree", "--name-only", "HEAD"))
	require.Equal(t, "A  core.md\n", git(t, dir, "status", "--porcelain"))
}
