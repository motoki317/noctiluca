package memory_test

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/memory"
	memoryusecase "github.com/motoki317/noctiluca/pkg/usecase/memory"
	"github.com/stretchr/testify/require"
)

func TestProcedureRest(t *testing.T) {
	frame, err := memoryusecase.Procedure(newStore(t), nil)(t.Context(), domain.RestSchedule)
	require.NoError(t, err)
	require.Contains(t, frame, "If schedules/rest.md exists in memory, read it first. Each of its steps says where it fits in this procedure, or quotes the sentence here that it replaces. Write a step that replaces a sentence here only when the owner asks for it.")
	require.Contains(t, frame, "`short-term.md`")
	require.Contains(t, frame, "`core.md`")
	require.Contains(t, frame, "Do not change `owner/`")
	require.Contains(t, frame, "## Save what the next process needs\n")
	require.Contains(t, frame, "## Learn general principles\n")
	require.Contains(t, frame, "## Forget\n")
	require.Contains(t, frame, "## Restructure\n")
	require.Contains(t, frame, "## Check and report\n")
	require.Contains(t, frame, "## Rest\n")
	require.NotContains(t, frame, "<!--")
}

func TestProcedureHeartbeat(t *testing.T) {
	frame, err := memoryusecase.Procedure(newStore(t), nil)(t.Context(), domain.HeartbeatSchedule)
	require.NoError(t, err)
	require.Contains(t, frame, "If schedules/heartbeat.md exists in memory, read it first. Each of its steps says where it fits in this procedure, or quotes the sentence here that it replaces. Write a step that replaces a sentence here only when the owner asks for it.")
	require.Contains(t, frame, "`short-term.md`")
	require.Contains(t, frame, "## Check each item\n")
	require.Contains(t, frame, "## Report\n")
	require.Contains(t, frame, "## Record\n")
	require.NotContains(t, frame, "<!--")
}

func TestProcedureUnknown(t *testing.T) {
	text, err := memoryusecase.Procedure(nil, nil)(t.Context(), "unknown")
	require.ErrorContains(t, err, "unknown")
	require.Empty(t, text)
}

func newStore(t *testing.T) domain.MemoryStore {
	t.Helper()
	store, err := memory.New(t.Context(), memory.Config{Path: t.TempDir()})
	require.NoError(t, err)
	return store
}

type readHistory struct {
	domain.EventRepository
	dir string
}

func (h readHistory) LastMemoryReads(_ context.Context, dir string, paths []string) (map[string]time.Time, error) {
	if dir != h.dir || !slices.Contains(paths, "private/a.md") {
		return nil, fs.ErrNotExist
	}
	return map[string]time.Time{"private/a.md": time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local).UTC()}, nil
}

func TestProcedureMemoryFiles(t *testing.T) {
	local := time.Local
	time.Local = time.FixedZone("UTC+9", 9*60*60)
	t.Cleanup(func() { time.Local = local })

	store := newStore(t)
	procedure := memoryusecase.Procedure(store, readHistory{dir: store.Dir()})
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

Memory files (last read in local time):
- core.md — bytes: 5, never read
- private.md — bytes: 0, never read
- private/a.md — bytes: 7, read 2026-12-01
- short-term.md — bytes: 47, entries: 3, never read
`
	for _, schedule := range []string{domain.HeartbeatSchedule, domain.RestSchedule} {
		input, err := procedure(t.Context(), schedule)
		require.NoError(t, err)
		require.True(t, strings.HasSuffix(input, block), input)
	}
	require.NoError(t, os.WriteFile(filepath.Join(store.Dir(), "short-term.md"), []byte("+ a\n+ b"), 0600))
	input, err := procedure(t.Context(), domain.HeartbeatSchedule)
	require.NoError(t, err)
	require.Contains(t, input, "- short-term.md — bytes: 7, entries: 2")
}

func TestProcedureHistoryError(t *testing.T) {
	input, err := memoryusecase.Procedure(newStore(t), readHistory{})(t.Context(), domain.RestSchedule)
	require.ErrorIs(t, err, fs.ErrNotExist)
	require.Empty(t, input)
}

type unreadableStore struct{ domain.MemoryStore }

func (unreadableStore) Read(context.Context, string) (string, error) {
	return "", fs.ErrPermission
}

func TestProcedureReadError(t *testing.T) {
	store := unreadableStore{newStore(t)}
	require.NoError(t, os.WriteFile(filepath.Join(store.Dir(), "core.md"), nil, 0600))
	input, err := memoryusecase.Procedure(store, nil)(t.Context(), domain.RestSchedule)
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
			procedure := memoryusecase.Procedure(store, nil)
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
