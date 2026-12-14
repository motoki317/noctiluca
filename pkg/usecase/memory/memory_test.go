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
	require.Contains(t, prompt, "Subagents and background commands also commit here. Commit only the paths you changed.")
	require.Contains(t, prompt, "stage only your own hunks, and commit only what you staged. Retry if git reports a lock.")
	require.Contains(t, prompt, "short-term.md: at most ten tasks that you are working on and that no input will bring back to you.")
	require.Contains(t, prompt, "Give each task one line that starts with `- `: a link to its source, its next action, and its done condition.")
	require.Contains(t, prompt, "For a conversation, use the IDs that its inputs show.")
	require.Contains(t, prompt, "When you take on such a task, add it at once.")
	require.Contains(t, prompt, "When ten tasks fill the file, defer one with a wake_at note, or ask the owner which one waits.")
	require.Contains(t, prompt, "Add no entry for an offer, or for a wait that an input ends and explains")
	require.Contains(t, prompt, "For a check at a later time, call wake_at with a note that says what to do and where to post.")
	require.Contains(t, prompt, "Write no page for a single task.")
	require.Contains(t, prompt, "- Put each fact in the first place that fits, or write nothing:\n  1. Its source holds it")
	require.Contains(t, prompt, "When you move a fact, read the destination in full and delete what the fact replaces there.")
	require.Contains(t, prompt, "A file over 8 KB holds stale or misplaced facts. Delete them or move them by the rule above. Never reword them to fit.")
	require.NotContains(t, prompt, "long-term/")
	require.Contains(t, prompt, "The heartbeat and rest schedules send procedures built into noctiluca. schedules/heartbeat.md and schedules/rest.md hold this instance's own steps for them.")
	require.Contains(t, prompt, "Follow the rest procedure only when the nightly schedule sends it.\n")
	require.NotContains(t, prompt, "when you judge that your context needs a fresh start")
	prompt, err = memoryusecase.Prompt(nil, "", nil)(t.Context(), domain.ToolSession{})
	require.NoError(t, err)
	require.NotContains(t, prompt, "Memory notes:")
}

func TestPromptRemoteBackup(t *testing.T) {
	const bullet = "- The memory repository pushes to a remote backup that nothing else writes. Push after each commit. If a push is rejected, run `git push --force-with-lease`. Never pull. If a push fails for another reason, tell the owner.\n"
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
