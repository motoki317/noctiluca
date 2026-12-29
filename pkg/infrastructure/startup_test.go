package infrastructure_test

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/agy"
	"github.com/motoki317/noctiluca/pkg/infrastructure/claude"
	"github.com/motoki317/noctiluca/pkg/infrastructure/codex"
	"github.com/motoki317/noctiluca/pkg/infrastructure/opencode"
)

func TestStartupStderr(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", dir)
	path := filepath.Join(dir, "cli")
	require.NoError(t, os.WriteFile(path, []byte(`#!/bin/sh
if [ "$1" = --version ]; then echo 2.1.316; exit 0; fi
echo "unsupported option: $NOCTILUCA_HUB_BEARER $(printenv "$TEST_KEY")" >&2
exit 1
`), 0700))
	cmd := []string{path}
	for _, tc := range []struct {
		name, key string
		adapter   domain.ModelAdapter
	}{
		{"agy", "GEMINI_API_KEY", agy.New(cmd, "")},
		{"claude", "CLAUDE_CODE_OAUTH_TOKEN", claude.New(cmd)},
		{"codex", "CODEX_ACCESS_TOKEN", codex.New(cmd, false)},
		{"opencode", "OPENCODE_API_KEY", opencode.New(cmd, "")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(tc.key, "private-key")
			t.Setenv("TEST_KEY", tc.key)
			var logs bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
			t.Cleanup(func() { slog.SetDefault(previous) })
			_, err := tc.adapter.Open(t.Context(), domain.ModelSessionConfig{Workdir: dir, ToolHub: domain.MCPEndpoint{BearerToken: "private-bearer"}})
			require.Error(t, err)
			require.Equal(t, 1, strings.Count(logs.String(), "level=WARN"))
			require.Contains(t, logs.String(), "unsupported option: [redacted] [redacted]")
			require.NotContains(t, logs.String()+err.Error(), "private-")
			require.NotContains(t, err.Error(), "unsupported option")
			require.ErrorContains(t, err, "noctiluca's log")
		})
	}
}
