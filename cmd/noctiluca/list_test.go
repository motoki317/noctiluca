package main

import (
	"bytes"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/repository"
)

func TestAlarmList(t *testing.T) {
	path := writeConfig(t, "database:\n  path: alarms.db\n")
	dbPath := filepath.Join(filepath.Dir(path), "alarms.db")
	_, err := runList(t, path, "alarm")
	require.Error(t, err)
	require.NoFileExists(t, dbPath)
	db, err := repository.New(t.Context(), repository.Config{Path: dbPath})
	require.NoError(t, err)
	defer db.Close()
	long := strings.Repeat("あ", 40) + "\n\t" + strings.Repeat("い", 40)
	once := time.Date(2030, 1, 2, 3, 4, 0, 0, time.UTC)
	alarms := repository.NewScheduleRepository(db)
	for _, alarm := range []domain.Alarm{
		{Prompt: long, NextRun: once},
		{Prompt: "post the summary", Cron: "30 8 * * *", TZ: "Asia/Kolkata", NextRun: once.Add(-4 * time.Minute)},
	} {
		_, err := alarms.CreateAlarm(t.Context(), alarm)
		require.NoError(t, err)
	}
	tx, err := db.Begin()
	require.NoError(t, err)
	defer tx.Rollback()
	_, err = tx.Exec(`DELETE FROM alarms`)
	require.NoError(t, err)

	local := once.Local().Format(listTimeLayout)
	table, err := runList(t, path, "alarm")
	require.NoError(t, err)
	require.Equal(t, "NEXT RUN ID REPEATS PROMPT\n"+
		"2030-01-02 08:30 IST 2 30 8 * * * post the summary\n"+
		local+" 1 "+strings.Repeat("あ", 40)+" "+strings.Repeat("い", 39)+"…\n", squeeze(table))
	item, err := runList(t, path, "alarm", "1")
	require.NoError(t, err)
	facts, text, _ := strings.Cut(item, "\n\n")
	require.Equal(t, "NEXT RUN ID REPEATS\n"+local+" 1 ", squeeze(facts))
	require.Equal(t, long+"\n", text)
	_, err = runList(t, path, "alarm", "3")
	require.Error(t, err)
}

func TestWatchList(t *testing.T) {
	path := writeConfig(t, "database:\n  path: watches.db\n")
	db, err := repository.New(t.Context(), repository.Config{Path: filepath.Join(filepath.Dir(path), "watches.db")})
	require.NoError(t, err)
	defer db.Close()
	command := "# Wait for the deploy.\nwhile ! deployed; do\n\tsleep 60\ndone\n\n" + strings.Repeat("x", 80)
	deadline := time.Date(2030, 1, 2, 3, 4, 0, 0, time.UTC)
	watches := repository.NewWatchRepository(db)
	for _, watch := range []domain.Watch{
		{Command: command, CWD: "/work", Deadline: deadline},
		{Command: "make test", CWD: "/", Deadline: deadline.Add(-time.Hour)},
		{Command: "deleted", CWD: "/", Deadline: deadline},
	} {
		_, err := watches.Add(t.Context(), watch)
		require.NoError(t, err)
	}
	_, err = watches.Delete(t.Context(), 3)
	require.NoError(t, err)
	tx, err := db.Begin()
	require.NoError(t, err)
	defer tx.Rollback()
	_, err = tx.Exec(`DELETE FROM watches`)
	require.NoError(t, err)

	table, err := runList(t, path, "watch")
	require.NoError(t, err)
	require.Equal(t, "DEADLINE ID COMMAND\n"+
		deadline.Add(-time.Hour).Local().Format(listTimeLayout)+" 2 make test\n"+
		deadline.Local().Format(listTimeLayout)+" 1 # Wait for the deploy. while ! deployed; do sleep 60 done "+strings.Repeat("x", 22)+"…\n", squeeze(table))
	item, err := runList(t, path, "watch", "1")
	require.NoError(t, err)
	facts, text, _ := strings.Cut(item, "\n\n")
	require.Equal(t, "DEADLINE ID DIRECTORY\n"+deadline.Local().Format(listTimeLayout)+" 1 /work", squeeze(facts))
	require.Equal(t, command+"\n", text)
	_, err = runList(t, path, "watch", "3")
	require.Error(t, err)
}

func runList(t *testing.T, config, name string, id ...string) (string, error) {
	t.Helper()
	var stdout bytes.Buffer
	cmd := newRootCommand()
	cmd.SetOut(&stdout)
	cmd.SetArgs(append([]string{"-c", config, name, "list"}, id...))
	err := cmd.Execute()
	return stdout.String(), err
}

// The column widths depend on the name of the local time zone.
func squeeze(table string) string {
	return regexp.MustCompile(` +`).ReplaceAllString(table, " ")
}
