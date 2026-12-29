package newfile

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a", "b", "file")
	write := func(out io.Writer) error {
		_, err := io.WriteString(out, "data")
		return err
	}
	require.NoError(t, Write(path, write))
	for _, parent := range []string{filepath.Join(dir, "a"), filepath.Dir(path)} {
		info, err := os.Stat(parent)
		require.NoError(t, err)
		require.Equal(t, os.FileMode(0o700), info.Mode().Perm())
	}
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	require.ErrorIs(t, Write(path, write), os.ErrExist)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "data", string(data))
}

func TestWriteRemovesPartialFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file")
	err := Write(path, func(out io.Writer) error {
		_, err := io.WriteString(out, "partial")
		require.NoError(t, err)
		return io.ErrUnexpectedEOF
	})
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	require.NoFileExists(t, path)
}
