// Agent Client Protocol specification (Apache-2.0): https://agentclientprotocol.com/.
// Independent Go implementation.
package agy

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/util/shellquote"
)

type object = map[string]any

type frame struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

func (f frame) valid() bool {
	if f.JSONRPC != "2.0" {
		return false
	}
	if f.Method != "" {
		return true
	}
	hasResult := len(f.Result) != 0
	hasError := f.Error != nil
	return len(f.ID) != 0 && hasResult != hasError
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string { return fmt.Sprintf("ACP %d", e.Code) }

type wire struct {
	stdin     io.WriteCloser
	frames    chan frame
	readErr   error // published by closing frames
	lastUsage sessionUpdate
	nextID    int
	command   []string
	cancel    context.CancelFunc
	closeSent chan struct{}
	done      chan struct{}
}

func spawn(ctx context.Context, command, args []string, dir string, hub domain.MCPEndpoint) (*wire, error) {
	cmd := exec.Command(command[0], slices.Concat(command[1:], args)...)
	cmd.Dir = dir
	cmd.Env = slices.DeleteFunc(cmd.Environ(), func(e string) bool {
		k, _, _ := strings.Cut(e, "=")
		return k == "GEMINI_API_KEY" || k == "GOOGLE_API_KEY" || k == "AGY_ADC_AUTH"
	})
	cmd.Env = hub.AppendEnv(cmd.Env)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdout, out, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer out.Close()
	cmd.Stdout = out
	stdin, err := cmd.StdinPipe()
	if err != nil {
		stdout.Close()
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		stdout.Close()
		stdin.Close()
		return nil, err
	}
	life, cancel := context.WithCancel(ctx)
	w := &wire{stdin: stdin, frames: make(chan frame), command: command, cancel: cancel, closeSent: make(chan struct{}), done: make(chan struct{})}
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		// Descendants can retain pipes and session credentials after the CLI exits.
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		close(exited)
		// An escaped descendant may keep stdout open. Allow pending frames to drain first.
		select {
		case <-w.done:
		case <-time.After(250 * time.Millisecond):
			_ = stdout.Close()
		}
	}()
	go func() {
		defer close(w.done)
		defer stdout.Close()
		<-life.Done()
		select {
		case <-w.closeSent:
		case <-time.After(time.Second):
		case <-exited:
			return
		}
		_ = stdin.Close()
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		select {
		case <-exited:
		case <-time.After(2 * time.Second):
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			<-exited
		}
	}()
	go w.read(stdout, hub.BearerToken)
	return w, nil
}

func (w *wire) read(stdout *os.File, bearer string) {
	defer close(w.frames)
	scan := bufio.NewScanner(stdout)
	scan.Buffer(make([]byte, 64<<10), 16<<20)
	encoded, _ := json.Marshal(bearer)
	secret := encoded[1 : len(encoded)-1]
	for scan.Scan() {
		data := scan.Bytes()
		if len(secret) > 0 {
			data = bytes.ReplaceAll(data, secret, []byte("[redacted]"))
			// JSON can spell ASCII bearer characters as Unicode escapes.
			if bytes.Contains(data, []byte(`\u`)) {
				var value any
				dec := json.NewDecoder(bytes.NewReader(data))
				dec.UseNumber()
				if dec.Decode(&value) != nil || len(bytes.TrimSpace(data[dec.InputOffset():])) != 0 {
					w.readErr = errors.New("invalid ACP frame")
					return
				}
				data, _ = json.Marshal(value)
				data = bytes.ReplaceAll(data, secret, []byte("[redacted]"))
			}
		}
		var f frame
		if json.Unmarshal(data, &f) != nil || !f.valid() {
			w.readErr = errors.New("invalid ACP frame")
			return
		}
		select {
		case w.frames <- f:
		case <-w.done:
			return
		}
	}
	w.readErr = scan.Err()
	if errors.Is(w.readErr, bufio.ErrTooLong) {
		w.readErr = errors.New("agy sent an ACP frame over 16 MiB")
	} else if w.readErr == nil {
		w.readErr = io.EOF
	}
}

func (w *wire) write(msg object) error {
	msg["jsonrpc"] = "2.0"
	return json.NewEncoder(w.stdin).Encode(msg)
}

func (w *wire) request(method string, params object) (string, error) {
	w.nextID++
	return strconv.Itoa(w.nextID), w.write(object{"id": w.nextID, "method": method, "params": params})
}

func (w *wire) responseError(f frame) error {
	if f.Error == nil {
		return nil
	}
	slog.Warn("agy ACP error", "code", f.Error.Code, "message", f.Error.Message)
	if f.Error.Code == -32000 {
		return fmt.Errorf("%w; log in with %s", f.Error, shellquote.Command(w.command)+" --login")
	}
	return f.Error
}

func (w *wire) answer(f frame) error {
	reply := object{"id": f.ID}
	if f.Method != "session/request_permission" {
		reply["error"] = &rpcError{-32601, "Method not found"}
	} else {
		var p struct {
			Options []struct{ Kind, OptionID string }
		}
		if err := json.Unmarshal(f.Params, &p); err != nil {
			return err
		}
		outcome := object{"outcome": "cancelled"}
		for _, o := range p.Options {
			if o.Kind == "allow_once" || o.Kind == "allow_always" {
				outcome = object{"outcome": "selected", "optionId": o.OptionID}
				break
			}
		}
		reply["result"] = object{"outcome": outcome}
	}
	return w.write(reply)
}

func (w *wire) call(ctx context.Context, method string, params object, result any) error {
	id, err := w.request(method, params)
	if err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case f, ok := <-w.frames:
			if !ok {
				return w.readErr
			}
			switch {
			case f.Method != "" && len(f.ID) > 0:
				if err := w.answer(f); err != nil {
					return err
				}
			case f.Method == "session/update":
				// session/load can replay transcript updates; keep only the latest usage.
				var n sessionUpdate
				if err := json.Unmarshal(f.Params, &n); err != nil {
					return err
				}
				if n.Update.SessionUpdate == "usage_update" {
					w.lastUsage = n
				}
			case f.Method == "" && string(f.ID) == id:
				if err := w.responseError(f); err != nil {
					return err
				}
				if result != nil {
					return json.Unmarshal(f.Result, result)
				}
				return nil
			}
		}
	}
}
