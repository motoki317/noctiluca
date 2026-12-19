package repository_test

import (
	"testing"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/repository"
	"github.com/stretchr/testify/require"
)

func TestOpenFollowupsSurviveRestart(t *testing.T) {
	ctx := t.Context()
	cfg := repository.Config{Path: t.TempDir() + "/followups.db"}
	db, err := repository.New(ctx, cfg)
	require.NoError(t, err)
	repo := repository.NewFollowupRepository(db)
	first, err := repo.Create(ctx, "first", "check")
	require.NoError(t, err)
	second, err := repo.Create(ctx, "second", "check")
	require.NoError(t, err)
	err = repo.UpdateNext(ctx, first, "updated")
	require.NoError(t, err)
	require.NoError(t, db.Close())
	db, err = repository.New(ctx, cfg)
	require.NoError(t, err)
	defer db.Close()
	repo = repository.NewFollowupRepository(db)
	followups, err := repo.List(ctx)
	require.NoError(t, err)
	require.Equal(t, []domain.Followup{{ID: first, Request: "first", Next: "updated"}, {ID: second, Request: "second", Next: "check"}}, followups)
	_, err = repo.Delete(ctx, second)
	require.NoError(t, err)
	next, err := repo.Create(ctx, "next", "check")
	require.NoError(t, err)
	require.Greater(t, next, second)
	_, err = repo.Delete(ctx, second)
	require.ErrorIs(t, err, domain.ErrNotFound)
}
