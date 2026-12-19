package toolhub_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/repository"
	"github.com/motoki317/noctiluca/pkg/usecase/followups"
	"github.com/motoki317/noctiluca/pkg/usecase/reconcile"
	"github.com/stretchr/testify/require"
)

type modelFake struct{ domain.ModelAdapter }

func (*modelFake) CanCompact() bool { return true }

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

func TestAlarmTools(t *testing.T) {
	h := startHub(t)
	db, err := repository.New(t.Context(), repository.Config{Path: filepath.Join(t.TempDir(), "test.db")})
	require.NoError(t, err)
	defer db.Close()
	r := reconcile.New(reconcile.Config{}, nil, repository.NewScheduleRepository(db), nil, nil, &modelFake{}, nil)
	require.NoError(t, h.AddSource("core", r.Tools()))
	endpoint, err := h.OpenSession("room")
	require.NoError(t, err)
	c := client(t, endpoint)
	type args = map[string]any
	at := time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	const cron = "0 9 * * *"
	for _, in := range []args{
		{"prompt": "check"}, {"prompt": "check", "at": at, "cron": cron, "tz": "UTC"}, {"prompt": "check", "at": at, "cron": cron}, {"prompt": "check", "at": at, "tz": "UTC"}, {"prompt": "check", "cron": cron}, {"prompt": " ", "at": at}, {"prompt": "check", "at": "2000-01-01T00:00:00Z"}, {"prompt": "check", "at": "2100-01-01T00:00:00"}, {"prompt": "check", "cron": cron, "tz": "Bad/Zone"}, {"prompt": "check", "cron": "@daily", "tz": "UTC"},
	} {
		require.True(t, call(t, c, "alarm_create", in).IsError, in)
	}
	check := func(name string, in args, want string) {
		t.Helper()
		out := call(t, c, "alarm_"+name, in)
		require.False(t, out.IsError, out.Content)
		require.JSONEq(t, want, out.Content[0].(*mcp.TextContent).Text)
	}
	check("list", args{}, `[]`)
	check("create", args{"prompt": "check", "at": at}, `{"id":1,"next_run":"`+at+`"}`)
	entry := `{"id":1,"prompt":"check","next_run":"` + at + `"}`
	check("list", args{}, `[`+entry+`]`)
	check("delete", args{"id": 1}, entry)
	require.True(t, call(t, c, "alarm_delete", args{"id": 1}).IsError)
	check("list", args{}, `[]`)
	require.False(t, call(t, c, "alarm_create", args{"prompt": "repeat", "cron": cron, "tz": "Asia/Tokyo"}).IsError)
}
