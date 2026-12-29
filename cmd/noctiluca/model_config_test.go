package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestModelConfigSelection(t *testing.T) {
	for _, tc := range []struct {
		body, kind string
		command    []string
	}{
		{body: "model: {type: codex}", kind: "codex", command: []string{"codex", "app-server", "-c", "approval_policy=never", "-c", "sandbox_mode=danger-full-access"}},
		{body: "model: {type: claude}", kind: "claude", command: []string{"claude"}},
		{body: "model: {type: pi}", kind: "pi", command: []string{"pi"}},
		{body: "model: {type: freehand}", kind: "freehand", command: []string{"freehand"}},
		{body: "model: {type: agy}", kind: "agy", command: []string{"agy", "acp"}},
		{body: "model:\n  type: opencode\n  name: provider/model", kind: "opencode", command: []string{"opencode", "serve"}},
		{body: "model: {type: agy, command: [agy, acp, --gemini-dir, /instance]}", kind: "agy", command: []string{"agy", "acp", "--gemini-dir", "/instance"}},
	} {
		t.Run(tc.body, func(t *testing.T) {
			path := writeConfig(t, tc.body)
			config, err := loadConfig(path)
			require.NoError(t, err)
			require.Equal(t, tc.kind, config.Model.Type)
			require.Equal(t, tc.command, config.Model.Command)
		})
	}
	for _, body := range []string{"model: {}", "model: {command: [claude]}", "model: {type: unknown}"} {
		_, err := loadConfig(writeConfig(t, body))
		require.EqualError(t, err, "model.type must be one of agy, claude, codex, freehand, opencode, pi")
	}
}

func TestModelName(t *testing.T) {
	for _, body := range []string{"model: {type: claude, name: test-model}", "model: {type: freehand, name: test-model}"} {
		_, err := loadConfig(writeConfig(t, body))
		require.EqualError(t, err, "model.name requires model.type agy or opencode; for other types, set the model in model.command")
	}
	config, err := loadConfig(writeConfig(t, "model: {type: agy, name: test-model}"))
	require.NoError(t, err)
	require.Equal(t, "test-model", config.Model.Name)
	_, err = loadConfig(writeConfig(t, "model:\n  type: opencode\n  name: missing-provider"))
	require.ErrorContains(t, err, "provider/model")
}

func TestModelCommandShape(t *testing.T) {
	for _, value := range []string{"claude --x", "[]", `['', --x]`, "null", "{}"} {
		t.Run(value, func(t *testing.T) {
			_, err := loadConfig(writeConfig(t, "model: {type: claude, command: "+value+"}"))
			require.ErrorContains(t, err, "model.command must be a non-empty list of strings")
		})
	}
	_, err := loadConfig(writeConfig(t, "model: {type: claude, command: [claude, --max-turns, 10]}"))
	require.EqualError(t, err, "model.command[2] must be a string; quote it")
}

func TestDaybreakRequiresCodex(t *testing.T) {
	for _, kind := range []string{"claude", "freehand", "agy"} {
		_, err := loadConfig(writeConfig(t, "model: {type: "+kind+", daybreak: true}"))
		require.EqualError(t, err, "model.daybreak requires model.type codex")
	}
	c, err := loadConfig(writeConfig(t, "model: {type: codex, daybreak: true, command: [custom, app-server]}"))
	require.NoError(t, err)
	require.True(t, c.Model.Daybreak)
	require.Equal(t, []string{"custom", "app-server"}, c.Model.Command)
}
