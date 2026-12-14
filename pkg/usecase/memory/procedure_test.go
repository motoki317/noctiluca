package memory_test

import (
	"testing"

	"github.com/motoki317/noctiluca/pkg/domain"
	memoryusecase "github.com/motoki317/noctiluca/pkg/usecase/memory"
	"github.com/stretchr/testify/require"
)

func TestProcedureRest(t *testing.T) {
	frame, err := memoryusecase.Procedure(t.Context(), domain.RestSchedule)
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
	frame, err := memoryusecase.Procedure(t.Context(), domain.HeartbeatSchedule)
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
	text, err := memoryusecase.Procedure(t.Context(), "unknown")
	require.ErrorContains(t, err, "unknown")
	require.Empty(t, text)
}
