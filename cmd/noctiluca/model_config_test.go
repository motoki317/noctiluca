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
		{body: "{}", kind: "claude", command: []string{"claude"}},
		{body: "model: {type: claude}", kind: "claude", command: []string{"claude"}},
		{body: "model: {type: freehand}", kind: "freehand", command: []string{"freehand"}},
		{body: "model: {type: agy}", kind: "agy", command: []string{"agy", "acp"}},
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
	_, err := loadConfig(writeConfig(t, "model: {type: unknown}"))
	require.ErrorContains(t, err, "model.type must be claude, freehand, or agy")
}

func TestModelConfigEnvironment(t *testing.T) {
	t.Setenv("NOCTILUCA_MODEL_TYPE", "freehand")
	t.Setenv("NOCTILUCA_MODEL_REASONING_EFFORT", "low")
	config, err := loadConfig(writeConfig(t, "{}"))
	require.NoError(t, err)
	require.Equal(t, "freehand", config.Model.Type)
	require.Equal(t, []string{"freehand"}, config.Model.Command)
	require.Equal(t, "low", config.Model.ReasoningEffort)
}

func TestFreehandReasoningEffort(t *testing.T) {
	config, err := loadConfig(writeConfig(t, "model: {type: freehand, reasoning_effort: xhigh}"))
	require.NoError(t, err)
	require.Equal(t, "xhigh", config.Model.ReasoningEffort)
}

func TestOtherModelsRejectReasoningEffort(t *testing.T) {
	for _, body := range []string{
		"model: {reasoning_effort: low}",
		"model: {type: agy, reasoning_effort: low}",
		"model: {type: claude, reasoning_effort: null}",
		"model: {type: claude, reasoning_effort: {}}",
	} {
		_, err := loadConfig(writeConfig(t, body))
		require.EqualError(t, err, "model.reasoning_effort requires model.type freehand")
	}
	t.Setenv("NOCTILUCA_MODEL_REASONING_EFFORT", "")
	_, err := loadConfig(writeConfig(t, "{}"))
	require.EqualError(t, err, "model.reasoning_effort requires model.type freehand")
}

func TestModelCommandShape(t *testing.T) {
	for _, value := range []string{"claude --x", "[]", `['', --x]`, "null", "{}"} {
		t.Run(value, func(t *testing.T) {
			_, err := loadConfig(writeConfig(t, "model: {command: "+value+"}"))
			require.ErrorContains(t, err, "model.command must be a non-empty list of strings")
		})
	}
	_, err := loadConfig(writeConfig(t, "model: {command: [claude, --max-turns, 10]}"))
	require.EqualError(t, err, "model.command[2] must be a string; quote it")
	for _, value := range []string{"", "[claude]"} {
		t.Setenv("NOCTILUCA_MODEL_COMMAND", value)
		_, err := loadConfig(writeConfig(t, "model: {command: [claude]}"))
		require.EqualError(t, err, "unset NOCTILUCA_MODEL_COMMAND and write model.command as a list in the config file")
	}
}

func TestModelExecutableMigration(t *testing.T) {
	const message = "replace model.executable with model.command, a list such as [claude, --strict-mcp-config]"
	for _, value := range []string{"claude", "null", `''`, "{}"} {
		_, err := loadConfig(writeConfig(t, "model: {executable: "+value+"}"))
		require.ErrorContains(t, err, message)
	}
	t.Setenv("NOCTILUCA_MODEL_EXECUTABLE", "")
	_, err := loadConfig(writeConfig(t, "{}"))
	require.EqualError(t, err, "unset NOCTILUCA_MODEL_EXECUTABLE and set model.command to a list such as [claude, --strict-mcp-config] in the config file")
}
