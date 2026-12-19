package toolhub_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/repository"
	"github.com/motoki317/noctiluca/pkg/usecase/followups"
	"github.com/motoki317/noctiluca/pkg/usecase/reconcile"
	"github.com/stretchr/testify/require"
)

type modelFake struct{ domain.ModelAdapter }

func (*modelFake) CanCompact() bool { return true }

func TestSharedScheduleTools(t *testing.T) {
	h := startHub(t)
	db, err := repository.New(t.Context(), repository.Config{Path: filepath.Join(t.TempDir(), "test.db")})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	schedules := repository.NewScheduleRepository(db)
	r := reconcile.New(reconcile.Config{}, nil, schedules, nil, nil, &modelFake{}, nil)
	require.NoError(t, h.AddSource("schedules", r.Tools()))
	endpoint, err := h.OpenSession("room")
	require.NoError(t, err)
	c := client(t, endpoint)
	require.False(t, call(t, c, "schedule_add", map[string]any{"name": "daily", "cron": "0 9 * * *", "tz": "UTC", "prompt": "Check tasks"}).IsError)
	jobs, err := schedules.List(t.Context())
	require.NoError(t, err)
	require.Len(t, jobs, 1)
	require.False(t, call(t, c, "schedule_remove", map[string]any{"name": "daily"}).IsError)
	jobs, err = schedules.List(t.Context())
	require.NoError(t, err)
	require.Empty(t, jobs)

	builtIns := []domain.Schedule{
		{Name: domain.HeartbeatSchedule, Cron: "@every 1h", TZ: "UTC"},
		{Name: domain.RestSchedule, Cron: "0 0 * * *", TZ: "UTC"},
	}
	require.NoError(t, r.Install(t.Context(), builtIns))
	installed, err := schedules.List(t.Context())
	require.NoError(t, err)
	require.Len(t, installed, len(builtIns))
	for _, job := range builtIns {
		t.Run(job.Name, func(t *testing.T) {
			add := call(t, c, "schedule_add", map[string]any{"name": job.Name, "cron": "0 9 * * *", "tz": "UTC", "prompt": "work"})
			require.True(t, add.IsError)
			remove := call(t, c, "schedule_remove", map[string]any{"name": job.Name})
			require.True(t, remove.IsError)
			require.Equal(t, add.Content, remove.Content)
		})
	}
	t.Run("empty prompt", func(t *testing.T) {
		result := call(t, c, "schedule_add", map[string]any{"name": "blank", "cron": "0 9 * * *", "tz": "UTC", "prompt": " \t"})
		require.True(t, result.IsError)
		require.Equal(t, "empty prompt", result.Content[0].(*mcp.TextContent).Text)
	})
	jobs, err = schedules.List(t.Context())
	require.NoError(t, err)
	require.Equal(t, installed, jobs)
}

func TestFollowupTools(t *testing.T) {
	h := startHub(t)
	db, err := repository.New(t.Context(), repository.Config{Path: filepath.Join(t.TempDir(), "test.db")})
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, h.AddSource("core", followups.Tools(repository.NewFollowupRepository(db))))
	endpoint, err := h.OpenSession("room")
	require.NoError(t, err)
	c := client(t, endpoint)
	type args = map[string]any
	check := func(name string, in args, want string) {
		t.Helper()
		out := call(t, c, "followup_"+name, in)
		require.False(t, out.IsError)
		require.JSONEq(t, want, out.Content[0].(*mcp.TextContent).Text)
	}
	limit := strings.Repeat("猫", 1000)
	for _, in := range []args{{"id": 1, "request": "ask", "next": "read"}, {"request": "　", "next": "read"}, {"request": "ask", "next": " "}, {"request": limit + "a", "next": "read"}, {"request": "ask", "next": limit + "a"}} {
		require.True(t, call(t, c, "followup_create", in).IsError)
	}
	check("create", args{"request": " 返信待ち ", "next": " read "}, `{"id":1}`)
	check("list", args{}, `[{"id":1,"request":"返信待ち","next":"read"}]`)
	for _, in := range []args{{"id": 2, "next": "new"}, {"id": 1, "next": " "}, {"id": 1, "next": limit + "a"}, {"id": 1, "request": "change", "next": "new"}} {
		require.True(t, call(t, c, "followup_update", in).IsError)
	}
	check("update", args{"id": 1, "next": limit}, `{"id":1}`)
	entry := `{"id":1,"request":"返信待ち","next":"` + limit + `"}`
	check("list", args{}, `[`+entry+`]`)
	check("delete", args{"id": 1}, entry)
	require.True(t, call(t, c, "followup_delete", args{"id": 1}).IsError)
	check("list", args{}, `[]`)
}
