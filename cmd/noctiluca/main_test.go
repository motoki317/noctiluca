package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/motoki317/noctiluca/pkg/infrastructure/repository"
)

func TestRunConfig(t *testing.T) {
	for _, tt := range []struct {
		name     string
		file     string
		contents string
		path     string
		wantLog  string
		wantErr  string
	}{
		{name: "defaults", wantLog: "INFO"},
		{name: "default file", file: "config.yaml", contents: "log:\n  level: WARN\n", wantLog: "WARN"},
		{name: "explicit file", file: "custom.yaml", contents: "log:\n  level: ERROR\n", path: "custom.yaml", wantLog: "ERROR"},
		{name: "missing explicit file", path: "missing.yaml", wantErr: "read config"},
		{name: "invalid YAML", file: "config.yaml", contents: "log: [secret-value", wantErr: "invalid config"},
		{name: "scalar YAML", file: "config.yaml", contents: "secret-value", wantErr: "invalid config"},
		{name: "unknown field", file: "config.yaml", contents: "token: secret-value\n", wantErr: "invalid config"},
		{name: "invalid field type", file: "config.yaml", contents: "log:\n  level: [secret-value]\n", wantErr: "invalid config"},
		{name: "invalid field value", file: "config.yaml", contents: "heartbeat:\n  enabled: secret-value\n", wantErr: "invalid config"},
		{name: "invalid level", file: "config.yaml", contents: "log:\n  level: secret-value\n", wantErr: "invalid log.level"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			if tt.file != "" {
				require.NoError(t, os.WriteFile(tt.file, []byte(tt.contents), 0o600))
			}
			config, err := loadConfig(tt.path)
			if tt.wantErr == "" {
				require.NoError(t, err)
				assert.Equal(t, tt.wantLog, config.Log.Level)
			} else {
				require.ErrorContains(t, err, tt.wantErr)
				assert.NotContains(t, err.Error(), "secret-value")
			}
		})
	}
}

func TestVersionSkipsConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "invalid.yaml")
	require.NoError(t, os.WriteFile(path, []byte("log: ["), 0o600))
	var stdout, stderr bytes.Buffer
	cmd := newRootCommand()
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SetArgs([]string{"--config", path, "version"})
	require.NoError(t, cmd.Execute())
	assert.Equal(t, "dev (unknown)\n", stdout.String())
	assert.Empty(t, stderr.String())
}

func TestCheckConfig(t *testing.T) {
	t.Setenv("TEST_EVENTS_APP_TOKEN", "app-example")
	t.Setenv("TEST_EVENTS_BOT_TOKEN", "bot-example")
	for _, tc := range []struct{ name, config, wantErr string }{
		{"valid", eventsMessaging, ""},
		{"login secret not required", eventsMessaging + mcpEntry + preregisteredClient + "    client_secret: {file: missing}", ""},
		{"invalid YAML", "log: [", "invalid config: expected a YAML mapping"},
		{"missing messaging", "", "messaging requires at least one entry"},
		{"missing events token", eventsMessaging + "events: {listen: '127.0.0.1:1234', token: {file: missing}}", "events.token: cannot read token file"},
		{"invalid owner", "messaging: [{name: chat, type: discord, owner: abc, discord: {token: {env: TEST_EVENTS_APP_TOKEN}}}]", "messaging.chat: invalid Discord owner ID"},
		{"empty user", eventsMessaging + "    trust: {users: ['']}", `messaging entry "slack": accepted user ID must not be empty`},
		{"empty bot", eventsMessaging + "    conversations: [{id: C1, trust: {bots: ['']}}]", `messaging entry "slack": accepted bot ID must not be empty`},
		{"missing timezone", eventsMessaging + "cron: [{name: daily, cron: '0 9 * * *'}]", "schedule daily: schedule name and timezone are required"},
		{"rest descriptor", eventsMessaging + "rest: {cron: '@daily'}", "cron requires exactly five fields"},
		{"impossible rest", eventsMessaging + "rest: {cron: '0 4 31 2 *'}", "schedule rest: schedule has no future occurrence"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeConfig(t, tc.config)
			var stdout, stderr bytes.Buffer
			cmd := newRootCommand()
			cmd.SetOut(&stdout)
			cmd.SetErr(&stderr)
			cmd.SetArgs([]string{"-c", path, "check-config"})
			err := cmd.Execute()
			if tc.wantErr == "" {
				require.NoError(t, err)
				assert.Equal(t, "Config OK\n", stderr.String())
			} else {
				require.EqualError(t, err, tc.wantErr)
				assert.Empty(t, stderr.String())
			}
			assert.Empty(t, stdout.String())
			entries, err := os.ReadDir(filepath.Dir(path))
			require.NoError(t, err)
			require.Len(t, entries, 1)
			assert.Equal(t, filepath.Base(path), entries[0].Name())
		})
	}
}

func TestFollowupList(t *testing.T) {
	path := writeConfig(t, "database:\n  path: followups.db\n")
	dbPath := filepath.Join(filepath.Dir(path), "followups.db")
	var stdout bytes.Buffer
	list := func() error {
		cmd := newRootCommand()
		cmd.SetOut(&stdout)
		cmd.SetArgs([]string{"-c", path, "followup", "list"})
		return cmd.Execute()
	}
	require.Error(t, list())
	require.NoFileExists(t, dbPath)

	db, err := repository.New(t.Context(), repository.Config{Path: dbPath})
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, list())
	require.Empty(t, stdout.String())
	_, err = db.Exec(`INSERT INTO followups(id,request,next) VALUES (10,'waiting','ask'),(2,'review','read')`)
	require.NoError(t, err)
	tx, err := db.Begin()
	require.NoError(t, err)
	defer tx.Rollback()
	_, err = tx.Exec(`DELETE FROM followups`)
	require.NoError(t, err)
	require.NoError(t, list())
	require.Equal(t, "2: review\n  next: read\n10: waiting\n  next: ask\n", stdout.String())
}
