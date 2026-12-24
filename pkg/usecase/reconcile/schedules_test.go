package reconcile

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/motoki317/noctiluca/pkg/infrastructure/repository"
	"github.com/stretchr/testify/require"
)

func TestAlarmTools(t *testing.T) {
	db, err := repository.New(t.Context(), repository.Config{Path: filepath.Join(t.TempDir(), "test.db")})
	require.NoError(t, err)
	defer db.Close()
	r := New(Config{}, nil, repository.NewScheduleRepository(db), nil, nil, &modelFake{}, nil)
	type args = map[string]any
	call := func(name string, in args) (string, error) {
		t.Helper()
		for _, tool := range r.Tools() {
			if tool.Name != "alarm_"+name {
				continue
			}
			raw, err := json.Marshal(in)
			require.NoError(t, err)
			var schema jsonschema.Schema
			require.NoError(t, json.Unmarshal(tool.InputSchema, &schema))
			resolved, err := schema.Resolve(nil)
			require.NoError(t, err)
			// The hub rejects arguments that the schema forbids, so the handlers do not check them again.
			if err := resolved.Validate(in); err != nil {
				return "", err
			}
			out, err := tool.Handler(t.Context(), raw)
			return string(out), err
		}
		t.Fatalf("no tool alarm_%s", name)
		return "", nil
	}
	at := time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	const cron = "0 9 * * *"
	for _, in := range []args{
		{"prompt": "check"}, {"prompt": "check", "at": at, "cron": cron, "tz": "UTC"}, {"prompt": "check", "at": at, "cron": cron}, {"prompt": "check", "at": at, "tz": "UTC"}, {"prompt": "check", "cron": cron}, {"prompt": " ", "at": at}, {"prompt": "check", "at": "2000-01-01T00:00:00Z"}, {"prompt": "check", "at": "2100-01-01T00:00:00"}, {"prompt": "check", "cron": cron, "tz": "Bad/Zone"}, {"prompt": "check", "cron": "@daily", "tz": "UTC"},
	} {
		_, err := call("create", in)
		require.Error(t, err, in)
	}
	check := func(name string, in args, want string) {
		t.Helper()
		out, err := call(name, in)
		require.NoError(t, err)
		require.JSONEq(t, want, out)
	}
	check("list", args{}, `[]`)
	check("create", args{"prompt": "check", "at": at}, `{"id":1,"next_run":"`+at+`"}`)
	entry := `{"id":1,"prompt":"check","next_run":"` + at + `"}`
	check("list", args{}, `[`+entry+`]`)
	check("delete", args{"id": 1}, entry)
	_, err = call("delete", args{"id": 1})
	require.Error(t, err)
	check("list", args{}, `[]`)
	_, err = call("create", args{"prompt": "repeat", "cron": cron, "tz": "Asia/Tokyo"})
	require.NoError(t, err)
}
