package modelcli

import (
	"io"
	"os"
)

// OpenPrompt returns a file without a path, so that nothing stays behind when noctiluca is killed.
func OpenPrompt(text string) (*os.File, error) {
	file, err := os.CreateTemp("", "noctiluca-prompt-")
	if err != nil {
		return nil, err
	}
	err = os.Remove(file.Name())
	if err == nil {
		_, err = file.WriteString(text)
	}
	if err == nil {
		// On macOS, /dev/fd shares the offset of the inherited descriptor.
		_, err = file.Seek(0, io.SeekStart)
	}
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}
