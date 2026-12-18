package tasks_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/repository"
	"github.com/motoki317/noctiluca/pkg/usecase/tasks"
	"github.com/stretchr/testify/require"
)

func TestTaskTools(t *testing.T) {
	ctx := t.Context()
	db, err := repository.New(ctx, repository.Config{Path: t.TempDir() + "/db"})
	require.NoError(t, err)
	defer db.Close()
	tools := map[string]domain.Tool{}
	for _, tool := range tasks.Tools(repository.NewTaskRepository(db)) {
		tools[tool.Name] = tool
	}
	call := func(name, input, want string) {
		t.Helper()
		out, err := tools[name].Handler(ctx, json.RawMessage(input))
		require.NoError(t, err)
		require.JSONEq(t, want, string(out))
	}
	call("task_list", `{}`, `[]`)
	call("task_add", `{"text":" 返信待ち "}`, `{"id":1}`)
	call("task_list", `{}`, `[{"id":1,"text":"返信待ち"}]`)
	limit := strings.Repeat("猫", 1000)
	call("task_add", `{"id":1,"text":"`+limit+`"}`, `{"id":1}`)
	for _, bad := range []string{`{"text":"　 "}`, `{"id":2,"text":"unknown"}`, `{"id":0,"text":"unknown"}`, `{"id":1,"text":"` + limit + `猫"}`} {
		_, err := tools["task_add"].Handler(ctx, json.RawMessage(bad))
		require.Error(t, err)
	}
	call("task_list", `{}`, `[{"id":1,"text":"`+limit+`"}]`)
	call("task_delete", `{"id":1}`, `{"id":1}`)
	_, err = tools["task_delete"].Handler(ctx, json.RawMessage(`{"id":1}`))
	require.ErrorIs(t, err, domain.ErrNotFound)
	call("task_list", `{}`, `[]`)
}
