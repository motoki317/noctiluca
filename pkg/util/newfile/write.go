package newfile

import (
	"io"
	"os"
	"path/filepath"
)

func Write(path string, write func(io.Writer) error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	complete := false
	defer func() {
		if !complete {
			_ = out.Close()
			_ = os.Remove(path)
		}
	}()
	if err := write(out); err != nil {
		return err
	}
	err = out.Close()
	complete = err == nil
	return err
}
