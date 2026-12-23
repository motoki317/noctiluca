package toolhub_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/repository"
	"github.com/motoki317/noctiluca/pkg/usecase/reconcile"
	"github.com/stretchr/testify/require"
)

type modelFake struct{ domain.ModelAdapter }

func (*modelFake) CanCompact() bool { return true }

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
