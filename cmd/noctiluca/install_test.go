package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/motoki317/noctiluca/pkg/util/modelcli"
	"github.com/stretchr/testify/require"
)

func fakeCLI(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", os.Getenv("PATH"))
	modelCLIs["test"] = modelcli.CLI{
		Command: []string{"test-model"}, BinDir: "bin",
		Install: `mkdir -p "$HOME/bin" && ln -s "$(command -v sh)" "$HOME/bin/test-model"`,
	}
	t.Cleanup(func() { delete(modelCLIs, "test") })
	return filepath.Join(home, "bin", "test-model")
}

func TestModelAutoInstall(t *testing.T) {
	for _, tc := range []struct {
		options   string
		installed bool
		missing   string
	}{
		{"", true, ""},
		{", auto_install: false", false, "test-model"},
		{", command: [sh]", false, ""},
		{", command: [./test-model]", false, ""},
		{", command: [sh], auto_install: true", true, ""},
		{", command: [missing-wrapper], auto_install: true", true, "missing-wrapper"},
	} {
		t.Run(tc.options, func(t *testing.T) {
			file := fakeCLI(t)
			config, err := loadConfig(writeConfig(t, "model: {type: test"+tc.options+"}"))
			require.NoError(t, err)
			err = ensureModelCLI(t.Context(), config)
			if tc.missing != "" {
				require.ErrorContains(t, err, tc.missing)
			} else {
				require.NoError(t, err)
			}
			if !tc.installed {
				require.NoFileExists(t, file)
				return
			}
			require.FileExists(t, file)
			if tc.missing == "" {
				require.NoError(t, ensureModelCLI(t.Context(), config))
			}
		})
	}
}

func TestInstalledModelCLIPath(t *testing.T) {
	file := fakeCLI(t)
	require.NoError(t, exec.Command("bash", "-c", modelCLIs["test"].Install).Run())
	path := os.Getenv("PATH")
	config, err := loadConfig(writeConfig(t, "model: {type: test, command: [sh], auto_install: false}"))
	require.NoError(t, err)
	find := func() string {
		t.Helper()
		require.NoError(t, ensureModelCLI(t.Context(), config))
		found, err := exec.LookPath("test-model")
		require.NoError(t, err)
		return found
	}
	require.Equal(t, file, find())

	first := filepath.Join(t.TempDir(), "test-model")
	require.NoError(t, os.WriteFile(first, nil, 0700))
	t.Setenv("PATH", filepath.Dir(first)+":"+path)
	require.Equal(t, first, find())
}
