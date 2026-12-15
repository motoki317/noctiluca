package memory_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/memory"
	memoryusecase "github.com/motoki317/noctiluca/pkg/usecase/memory"
	"github.com/stretchr/testify/require"
)

func TestPromptMemoryNotes(t *testing.T) {
	t.Chdir(t.TempDir())
	store, err := memory.New(t.Context(), memory.Config{Path: "memory with spaces"})
	require.NoError(t, err)
	require.True(t, filepath.IsAbs(store.Dir()))
	require.NoError(t, os.WriteFile(filepath.Join(store.Dir(), "owner/rules.md"), []byte("Owner instructions"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(store.Dir(), "core.md"), []byte("Memory index"), 0600))
	prompt, err := memoryusecase.Prompt(store, "Messaging instructions", func(context.Context, domain.ToolSession) (string, error) { return "Hook instructions", nil })(t.Context(), domain.ToolSession{})
	require.NoError(t, err)
	require.Contains(t, prompt, strconv.Quote(store.Dir()))
	require.Contains(t, prompt, "Memory: owner/rules.md\nOwner instructions")
	require.Contains(t, prompt, "Memory: core.md\nMemory index")
	require.Contains(t, prompt, "Session and messaging notes:\nMessaging instructions")
	require.Contains(t, prompt, "Hook instructions")
	for _, rule := range []string{
		"Only the owner edits owner/, so propose changes to the owner.",
		"Keep in memory only what later runs need and no shared place should hold: principles that every turn needs in core.md",
		"Put any other fact once, where the people allowed to see it will look",
		"- When you take on a task that no input will bring back, add a line that starts with `- ` to short-term.md",
		"The file holds at most ten tasks",
		"schedules/ holds only files that a schedule or noctiluca opens by path, such as schedules/heartbeat.md and schedules/rest.md.",
		"- Forget whole facts that no later action needs. " +
			"Fold facts that share a principle into that principle, so that a later run still acts about the same. " +
			"In each fact that stays, keep the exact commands, numbers, and names that a run acts on. " +
			"Shorten memory only by forgetting, folding, and moving facts.\n",
		"Commit each change with a message that says why. Stage only your own paths and hunks",
	} {
		require.Contains(t, prompt, rule)
	}
	prompt, err = memoryusecase.Prompt(nil, "", nil)(t.Context(), domain.ToolSession{})
	require.NoError(t, err)
	require.NotContains(t, prompt, "Memory notes:")
}

func TestPromptRemoteBackup(t *testing.T) {
	const bullet = "- Push after each commit to the remote, a backup that nothing else writes. If a push is rejected, run `git push --force-with-lease`. Never pull. Tell the owner about any other push failure.\n"
	store, err := memory.New(t.Context(), memory.Config{Path: t.TempDir()})
	require.NoError(t, err)
	assemble := memoryusecase.Prompt(store, "", nil)
	prompt, err := assemble(t.Context(), domain.ToolSession{})
	require.NoError(t, err)
	require.NotContains(t, prompt, bullet)
	cmd := exec.Command("git", "-C", store.Dir(), "remote", "add", "backup", t.TempDir())
	for _, env := range os.Environ() {
		if !strings.HasPrefix(env, "GIT_") {
			cmd.Env = append(cmd.Env, env)
		}
	}
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	prompt, err = assemble(t.Context(), domain.ToolSession{})
	require.NoError(t, err)
	require.Contains(t, prompt, bullet)
}
