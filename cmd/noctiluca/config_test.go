package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/repository"
)

const slackEntry = "messaging:\n  - name: slack\n    type: slack\n    owner: U_OWNER\n"

func writeConfig(t *testing.T, contents string) string {
	t.Helper()
	if !strings.Contains(contents, "model:") {
		contents = "model: {type: claude}\n" + contents
	}
	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(contents), 0600))
	return path
}

func TestRunConfigFieldsAndPaths(t *testing.T) {
	path := writeConfig(t, `messaging:
  - name: slack
    type: slack
    owner: U_OWNER
    slack:
      app_token: {env: TEST_APP_TOKEN}
      bot_token: {file: bot-token}
model: {type: claude, command: [./claude, --config, ./settings]}
memory: {dir: memories}
database: {path: history.db}
rest: {cron: '30 4 * * *', tz: Europe/London}
`)
	t.Setenv("TEST_APP_TOKEN", "app-secret")
	require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(path), "bot-token"), []byte("bot-secret\n"), 0600))
	c, err := loadConfig(path)
	require.NoError(t, err)
	tokens, err := c.validateRun()
	require.NoError(t, err)
	require.Equal(t, "app-secret", tokens[0].Slack.AppToken)
	require.Equal(t, "bot-secret", tokens[0].Slack.BotToken)
	require.Equal(t, "30 4 * * *", c.Rest.Cron)
	require.Equal(t, "Europe/London", c.Rest.TZ)
	require.Equal(t, filepath.Join(filepath.Dir(path), "history.db"), c.Database.Path)
	require.Equal(t, filepath.Join(filepath.Dir(path), "memories"), c.Memory.Dir)
	require.Equal(t, []string{filepath.Join(filepath.Dir(path), "claude"), "--config", "./settings"}, c.Model.Command)
}

func TestSecretReferencesDoNotExposeValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	require.NoError(t, os.WriteFile(path, []byte("secret-value\n"), 0600))
	t.Setenv("TEST_TOKEN", "secret-value")
	t.Setenv("EMPTY_TOKEN", "")
	t.Setenv("WHITESPACE_TOKEN", "secret-value with spaces")
	for _, tc := range []struct {
		ref      secretRef
		required bool
		want     string
		fails    bool
	}{
		{ref: secretRef{Env: "TEST_TOKEN"}, want: "secret-value"},
		{ref: secretRef{File: path}, want: "secret-value"},
		{}, {required: true, fails: true},
		{ref: secretRef{Env: "EMPTY_TOKEN"}, fails: true},
		{ref: secretRef{Env: "WHITESPACE_TOKEN"}, fails: true},
		{ref: secretRef{File: "missing"}, fails: true},
		{ref: secretRef{Env: "TEST_TOKEN", File: path}, fails: true},
	} {
		value, err := tc.ref.read(tc.required)
		if tc.fails {
			require.Error(t, err)
			require.NotContains(t, err.Error(), "secret-value")
		} else {
			require.NoError(t, err)
			require.Equal(t, tc.want, value)
		}
	}
	for _, token := range []string{"secret-value", "{secret-value}", "{env:secret-value}"} {
		_, err := loadConfig(writeConfig(t, "messaging:\n  - name: slack\n    type: slack\n    slack: {bot_token: "+token+"}\n"))
		require.ErrorContains(t, err, "invalid config", token)
		require.NotContains(t, err.Error(), "secret-value", token)
	}
}

func TestRunValidationBeforeResources(t *testing.T) {
	for _, tc := range []struct{ yaml, want string }{
		{"", "messaging"},
		{"messaging: [{name: slack, type: slack}]\n", "owner"},
		{slackEntry, "slack.app_token"},
		{slackEntry + "heartbeat: {interval: -1s}\n", "interval"},
		{slackEntry + "    overrides: [{id: CCHANNEL}, {id: CCHANNEL}]\n", "unique"},
		{"messaging: [{type: slack, owner: U_OWNER}]", "names"},
		{"messaging: [{name: slack, type: slack, owner: U_OWNER}, {name: slack, type: slack, owner: U_OTHER}]", "unique"},
		{"messaging: [{name: slack, type: other, owner: U_OWNER}]", "type"},
		{"messaging: [{name: 'slack:team', type: slack, owner: U_OWNER}]", "names"},
		{"messaging: [{name: Slack, type: slack, owner: U_OWNER}]", "names"},
	} {
		c, err := loadConfig(writeConfig(t, tc.yaml))
		require.NoError(t, err)
		_, err = newApplication(t.Context(), c, nil)
		require.ErrorContains(t, err, tc.want)
		require.NoFileExists(t, c.Database.Path)
		require.NoDirExists(t, c.Memory.Dir)
		require.NoDirExists(t, c.Model.Workdir)
	}
}

func TestExampleConfig(t *testing.T) {
	example, err := os.ReadFile("../../config.example.yaml")
	require.NoError(t, err)
	path := writeConfig(t, string(example))
	for _, name := range []string{"slack-app-token", "slack-bot-token"} {
		require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(path), name), []byte("example\n"), 0600))
	}
	c, err := loadConfig(path)
	require.NoError(t, err)
	_, err = c.validateRun()
	require.NoError(t, err)
}

func TestEventsConfig(t *testing.T) {
	t.Run("file", func(t *testing.T) {
		path := writeConfig(t, "events: {listen: '127.0.0.1:1', token: {file: events-token}}\n")
		file := filepath.Join(filepath.Dir(path), "events-token")
		require.NoError(t, os.WriteFile(file, []byte("event-secret\n"), 0600))
		c, err := loadConfig(path)
		require.NoError(t, err)
		require.Equal(t, "127.0.0.1:1", c.Events.Listen)
		require.Equal(t, file, c.Events.Token.File)
		value, err := c.Events.Token.read(true)
		require.NoError(t, err)
		require.Equal(t, "event-secret", value)
	})
	t.Run("env", func(t *testing.T) {
		t.Setenv("TEST_EVENTS_TOKEN", "event-secret")
		c, err := loadConfig(writeConfig(t, "events: {listen: '127.0.0.1:65535', token: {env: TEST_EVENTS_TOKEN}}\n"))
		require.NoError(t, err)
		require.Equal(t, "127.0.0.1:65535", c.Events.Listen)
		value, err := c.Events.Token.read(true)
		require.NoError(t, err)
		require.Equal(t, "event-secret", value)
	})
	t.Run("disabled", func(t *testing.T) {
		c, err := loadConfig(writeConfig(t, ""))
		require.NoError(t, err)
		require.Empty(t, c.Events.Listen)
	})
}

const eventsMessaging = slackEntry + "    slack: {app_token: {env: TEST_EVENTS_APP_TOKEN}, bot_token: {env: TEST_EVENTS_BOT_TOKEN}}\n"

func TestEventsListen(t *testing.T) {
	t.Setenv("TEST_EVENTS_APP_TOKEN", "app-example")
	t.Setenv("TEST_EVENTS_BOT_TOKEN", "bot-example")
	t.Setenv("TEST_EVENTS_TOKEN", "event-secret")
	for _, addr := range []string{"0.0.0.0:8790", "[::]:8790", "localhost:8790", ":8790"} {
		t.Run(addr, func(t *testing.T) {
			c, err := loadConfig(writeConfig(t, eventsMessaging+"events: {listen: '"+addr+"', token: {env: TEST_EVENTS_TOKEN}}\n"))
			require.NoError(t, err)
			_, err = c.prepareRun()
			require.NoError(t, err)
		})
	}
}

func TestInvalidEventsRunConfig(t *testing.T) {
	t.Setenv("TEST_EVENTS_APP_TOKEN", "app-example")
	t.Setenv("TEST_EVENTS_BOT_TOKEN", "bot-example")
	for _, tc := range []struct {
		name, settings, want string
	}{
		{"missing port", "listen: '0.0.0.0'", "events.listen"},
		{"zero port", "listen: '127.0.0.1:0'", "events.listen"},
		{"port out of range", "listen: '127.0.0.1:65536'", "events.listen"},
		{"missing token", "listen: '0.0.0.0:1234'", "events.token"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := loadConfig(writeConfig(t, eventsMessaging+"events: {"+tc.settings+"}\n"))
			require.NoError(t, err)
			_, err = newApplication(t.Context(), c, nil)
			require.ErrorContains(t, err, tc.want)
			require.NoFileExists(t, c.Database.Path)
			require.NoDirExists(t, c.Model.Workdir)
		})
	}
}

func TestMalformedEventsTokenDoesNotExposeValues(t *testing.T) {
	t.Setenv("TEST_EVENTS_APP_TOKEN", "app-example")
	t.Setenv("TEST_EVENTS_BOT_TOKEN", "bot-example")
	t.Setenv("TEST_EVENTS_TOKEN", "event-example")
	t.Setenv("TEST_EMPTY_EVENTS_TOKEN", "")
	for _, tc := range []struct{ token, extra string }{
		{"secret-value", ""},
		{"[secret-value]", ""},
		{"{secret-value: {}}", ""},
		{"{secret-value}", ""},
		{"{env: [secret-value]}", ""},
		{"{env: TEST_EVENTS_TOKEN}", "events.token.secret-value: true\n"},
		{"{env: TEST_EMPTY_EVENTS_TOKEN}", "events.token: secret-value\n"},
	} {
		settings := "events: {listen: '127.0.0.1:1234', token: " + tc.token + "}\n" + tc.extra
		c, err := loadConfig(writeConfig(t, eventsMessaging+settings))
		if err == nil {
			_, err = newApplication(t.Context(), c, nil)
		}
		require.ErrorContains(t, err, "events.token", settings)
		require.NotContains(t, err.Error(), "secret-value", settings)
	}
}

func TestRemovedConfig(t *testing.T) {
	_, err := loadConfig(writeConfig(t, slackEntry))
	require.NoError(t, err)
	for fields, want := range map[string]string{
		"cron: []\n":              "'' has invalid keys: cron",
		"tasks: {timeout: 30m}\n": "'' has invalid keys: tasks",
		"model: {type: claude, turn_timeout: 2h}\n": "'model' has invalid keys: turn_timeout",
		"model: {type: claude, idle_timeout: 1h}\n": "'model' has invalid keys: idle_timeout",
	} {
		_, err = loadConfig(writeConfig(t, slackEntry+fields))
		require.ErrorContains(t, err, want)
	}
}

func TestEntryAndOverrideTrustRules(t *testing.T) {
	for _, tc := range []struct {
		name, fields string
		want         domain.AcceptRule
		wantErr      bool
	}{
		{"omitted", "", domain.AcceptRule{AnySender: true}, false},
		{"empty", "trust: {}", domain.AcceptRule{}, false},
		{"null", "trust: null", domain.AcceptRule{}, true},
		{"allowlist", "trust: {users: [U_MEMBER], bots: [U_ALERT]}", domain.AcceptRule{Users: []string{"U_MEMBER"}, Bots: []string{"U_ALERT"}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := loadConfig(writeConfig(t, "messaging:\n  - name: chat\n    type: slack\n    owner: U_OWNER\n    "+tc.fields+`
    overrides:
      - id: CINHERIT
        require_mention: true
      - id: CEMPTY
        trust: {}
      - id: CLISTED
        trust: {users: [U_OTHER]}
`))
			if tc.wantErr {
				require.ErrorContains(t, err, "trust cannot be null")
				return
			}
			require.NoError(t, err)
			entry := c.Messaging[0]
			require.Equal(t, tc.want, entry.rule())
			inherited := tc.want
			inherited.RequireMention = true
			require.Equal(t, inherited, entry.Overrides[0].rule(entry))
			require.Equal(t, domain.AcceptRule{}, entry.Overrides[1].rule(entry))
			require.Equal(t, domain.AcceptRule{Users: []string{"U_OTHER"}}, entry.Overrides[2].rule(entry))
		})
	}
}

func TestRequireMentionOverride(t *testing.T) {
	for _, entry := range []bool{false, true} {
		c, err := loadConfig(writeConfig(t, slackEntry+fmt.Sprintf(`    require_mention: %v
    overrides:
      - id: CINHERIT
        trust: {}
      - id: COFF
        require_mention: false
      - id: CON
        require_mention: true
`, entry)))
		require.NoError(t, err)
		m := c.Messaging[0]
		require.Equal(t, entry, m.rule().RequireMention)
		for i, want := range []bool{entry, false, true} {
			require.Equal(t, want, m.Overrides[i].rule(m).RequireMention, "entry=%v %s", entry, m.Overrides[i].ID)
		}
	}
}

func TestDisabledHeartbeatIsRemoved(t *testing.T) {
	t.Setenv("TEST_APP_TOKEN", "xapp-fake")
	t.Setenv("TEST_BOT_TOKEN", "xoxb-fake")
	c, err := loadConfig(writeConfig(t, slackEntry+"    slack:\n      app_token: {env: TEST_APP_TOKEN}\n      bot_token: {env: TEST_BOT_TOKEN}\nheartbeat: {enabled: false}\n"))
	require.NoError(t, err)
	db, err := repository.New(t.Context(), c.Database)
	require.NoError(t, err)
	require.NoError(t, repository.NewScheduleRepository(db).Save(t.Context(), domain.Schedule{Name: domain.HeartbeatSchedule, Cron: "0 * * * *", TZ: "UTC"}))
	require.NoError(t, db.Close())
	app, err := newApplication(t.Context(), c, nil)
	require.NoError(t, err)
	defer app.Shutdown(t.Context())
	jobs, err := repository.NewScheduleRepository(app.db).List(t.Context())
	require.NoError(t, err)
	require.Empty(t, jobs)
}

func TestModelWorkdirDefault(t *testing.T) {
	t.Setenv("TEST_APP_TOKEN", "xapp-fake")
	t.Setenv("TEST_BOT_TOKEN", "xoxb-fake")
	c, err := loadConfig(writeConfig(t, slackEntry+"    slack:\n      app_token: {env: TEST_APP_TOKEN}\n      bot_token: {env: TEST_BOT_TOKEN}\n"))
	require.NoError(t, err)
	require.Equal(t, filepath.Join(filepath.Dir(c.Database.Path), "work"), c.Model.Workdir)
	app, err := newApplication(t.Context(), c, nil)
	require.NoError(t, err)
	defer app.Shutdown(t.Context())
	stat, err := os.Stat(c.Model.Workdir)
	require.NoError(t, err)
	require.EqualValues(t, 0700, stat.Mode().Perm())
	files, err := os.ReadDir(c.Model.Workdir)
	require.NoError(t, err)
	require.Empty(t, files)
}
func TestRestRequiresFiveFields(t *testing.T) {
	c, err := loadConfig(writeConfig(t, slackEntry+"rest: {cron: '@daily'}\n"))
	require.NoError(t, err)
	_, err = c.validateRun()
	require.ErrorContains(t, err, "five fields")
}
