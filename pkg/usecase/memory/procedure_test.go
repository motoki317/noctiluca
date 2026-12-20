package memory_test

import (
	"testing"

	"github.com/motoki317/noctiluca/pkg/domain"
	memoryusecase "github.com/motoki317/noctiluca/pkg/usecase/memory"
	"github.com/stretchr/testify/require"
)

func TestProcedureUnknown(t *testing.T) {
	text, err := memoryusecase.Procedure(t.Context(), "unknown", "")
	require.ErrorContains(t, err, "unknown")
	require.Empty(t, text)
}

func TestProcedureFollowups(t *testing.T) {
	for _, schedule := range []string{domain.HeartbeatSchedule, domain.RestSchedule} {
		input, err := memoryusecase.Procedure(t.Context(), schedule, "1: first task\n  next: check")
		require.NoError(t, err)
		require.Contains(t, input, "1: first task\n  next: check")
	}
}
