package repository_test

import (
	"testing"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/repository"
	"github.com/stretchr/testify/require"
)

func TestOpenTasksSurviveRestart(t *testing.T) {
	ctx := t.Context()
	cfg := repository.Config{Path: t.TempDir() + "/tasks.db"}
	db, err := repository.New(ctx, cfg)
	require.NoError(t, err)
	repo := repository.NewTaskRepository(db)
	first, err := repo.Save(ctx, domain.Task{Text: "first"})
	require.NoError(t, err)
	second, err := repo.Save(ctx, domain.Task{Text: "second"})
	require.NoError(t, err)
	_, err = repo.Save(ctx, domain.Task{ID: first, Text: "updated"})
	require.NoError(t, err)
	require.NoError(t, db.Close())
	db, err = repository.New(ctx, cfg)
	require.NoError(t, err)
	defer db.Close()
	repo = repository.NewTaskRepository(db)
	tasks, err := repo.List(ctx)
	require.NoError(t, err)
	require.Equal(t, []domain.Task{{ID: first, Text: "updated"}, {ID: second, Text: "second"}}, tasks)
	require.NoError(t, repo.Delete(ctx, second))
	next, err := repo.Save(ctx, domain.Task{Text: "next"})
	require.NoError(t, err)
	require.Greater(t, next, second)
	require.ErrorIs(t, repo.Delete(ctx, second), domain.ErrNotFound)
}
