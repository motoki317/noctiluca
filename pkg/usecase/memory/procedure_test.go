package memory_test

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/memory"
	memoryusecase "github.com/motoki317/noctiluca/pkg/usecase/memory"
	"github.com/stretchr/testify/require"
)

func TestProcedureRest(t *testing.T) {
	frame, err := memoryusecase.Procedure(newStore(t))(t.Context(), domain.RestSchedule)
	require.NoError(t, err)
	require.Contains(t, frame, "If schedules/rest.md exists in memory, read it first. Each of its steps says where it fits in this procedure, or quotes the sentence here that it replaces. Write a step that replaces a sentence here only when the owner asks for it.")
	require.Contains(t, frame, "- Delete any step in schedules/rest.md that only repeats a step here.")
	require.Contains(t, frame, "## Forget\n")
	require.Contains(t, frame, "Review three pages under private/ or schedules/ with the oldest last commit, and each memory file that a commit changed in the last 24 hours.")
	require.Contains(t, frame, "Delete each page about a task that ended.")
	require.Contains(t, frame, "Keep the steps in a schedules/ file while a schedule or noctiluca opens that file by path.")
	require.Contains(t, frame, "Add an entry for each pending `watch` command that says what its result is for and where to post it.")
	require.Contains(t, frame, "- Keep a task in progress that no input will bring back, and the entry of each pending `watch`.")
	require.Contains(t, frame, "In each file over 8 KB, find the stale or misplaced facts that the memory notes say it holds, and delete or move them.")
	require.NotContains(t, frame, "<!--")
}

func TestProcedureHeartbeat(t *testing.T) {
	frame, err := memoryusecase.Procedure(newStore(t))(t.Context(), domain.HeartbeatSchedule)
	require.NoError(t, err)
	require.Contains(t, frame, "If schedules/heartbeat.md exists in memory, read it first. Each of its steps says where it fits in this procedure, or quotes the sentence here that it replaces. Write a step that replaces a sentence here only when the owner asks for it.")
	require.Contains(t, frame, "Delete any step in schedules/heartbeat.md that only repeats a step here.")
	require.Contains(t, frame, "Report an item only when a person must act on it before it can move on.")
	require.Contains(t, frame, "Edit an item only when its next action changed")
	require.Contains(t, frame, "If you changed nothing, commit nothing.")
	require.Contains(t, frame, "If its next action is yours and nothing blocks it, take that action.")
	require.NotContains(t, frame, "<!--")
}

func TestProcedureUnknown(t *testing.T) {
	text, err := memoryusecase.Procedure(nil)(t.Context(), "unknown")
	require.ErrorContains(t, err, "unknown")
	require.Empty(t, text)
}

func newStore(t *testing.T) domain.MemoryStore {
	t.Helper()
	store, err := memory.New(t.Context(), memory.Config{Path: t.TempDir()})
	require.NoError(t, err)
	return store
}

func TestProcedureMemoryFiles(t *testing.T) {
	store := newStore(t)
	procedure := memoryusecase.Procedure(store)
	require.NoError(t, os.Mkdir(filepath.Join(store.Dir(), "private"), 0700))
	for path, text := range map[string]string{
		"owner/soul.md": "Owner instructions",
		"core.md":       "café",
		"private.md":    "",
		"private/a.md":  "- fact\n",
		"short-term.md": "# Tasks\n\nProse\n- one\n  - nested\n* two\n12. three",
	} {
		require.NoError(t, os.WriteFile(filepath.Join(store.Dir(), path), []byte(text), 0600))
	}
	const block = `

Memory files (bytes):
- core.md: 5
- private.md: 0
- private/a.md: 7
- short-term.md: 47, 3 entries
`
	for _, schedule := range []string{domain.HeartbeatSchedule, domain.RestSchedule} {
		input, err := procedure(t.Context(), schedule)
		require.NoError(t, err)
		require.True(t, strings.HasSuffix(input, block), input)
	}
	require.NoError(t, os.WriteFile(filepath.Join(store.Dir(), "short-term.md"), []byte("+ a\n+ b"), 0600))
	input, err := procedure(t.Context(), domain.HeartbeatSchedule)
	require.NoError(t, err)
	require.Contains(t, input, "- short-term.md: 7, 2 entries")
}

type unreadableStore struct{ domain.MemoryStore }

func (unreadableStore) Read(context.Context, string) (string, error) {
	return "", fs.ErrPermission
}

func TestProcedureReadError(t *testing.T) {
	store := unreadableStore{newStore(t)}
	require.NoError(t, os.WriteFile(filepath.Join(store.Dir(), "core.md"), nil, 0600))
	input, err := memoryusecase.Procedure(store)(t.Context(), domain.RestSchedule)
	require.ErrorIs(t, err, fs.ErrPermission)
	require.Empty(t, input)
}

type disappearingStore struct{ domain.MemoryStore }

func (s disappearingStore) Read(ctx context.Context, path string) (string, error) {
	if path == "gone.md" {
		if err := os.Remove(filepath.Join(s.Dir(), path)); err != nil {
			return "", err
		}
	}
	return s.MemoryStore.Read(ctx, path)
}

func TestProcedureSkipsDisappearingFile(t *testing.T) {
	for _, schedule := range []string{domain.HeartbeatSchedule, domain.RestSchedule} {
		t.Run(schedule, func(t *testing.T) {
			store := disappearingStore{newStore(t)}
			procedure := memoryusecase.Procedure(store)
			for _, path := range []string{"core.md", "short-term.md"} {
				require.NoError(t, os.WriteFile(filepath.Join(store.Dir(), path), []byte("- task"), 0600))
			}
			want, err := procedure(t.Context(), schedule)
			require.NoError(t, err)
			gone := filepath.Join(store.Dir(), "gone.md")
			require.NoError(t, os.WriteFile(gone, nil, 0600))
			input, err := procedure(t.Context(), schedule)
			require.NoError(t, err)
			require.NoFileExists(t, gone)
			require.Equal(t, want, input)
		})
	}
}
