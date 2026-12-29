package opencode

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/motoki317/noctiluca/pkg/util/output"
)

type server struct {
	url, password, bearer, workdir string
	exited                         chan struct{}
}

func (s *server) credentials() []string {
	return []string{s.bearer, s.password, os.Getenv("OPENCODE_API_KEY")}
}

func (s *server) redact(text string) string {
	return output.Redact(text, s.credentials()...)
}

var client = http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
var errMissing = errors.New("opencode: HTTP 404")
var sessionID = regexp.MustCompile(`^ses_[a-zA-Z0-9_-]+$`)

func (s *server) request(ctx context.Context, path string, body any) (io.ReadCloser, error) {
	method := http.MethodGet
	var buf bytes.Buffer
	if body != nil {
		method = http.MethodPost
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			return nil, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, s.url+path, &buf)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth("opencode", s.password)
	req.Header.Set("x-opencode-directory", s.workdir)
	req.Header.Set("Content-Type", "application/json")
	if path == "event" {
		req.Header.Set("Accept", "text/event-stream")
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, errors.New("opencode request failed")
	}
	if res.StatusCode/100 != 2 {
		defer res.Body.Close()
		if res.StatusCode == http.StatusNotFound {
			_, _ = io.Copy(io.Discard, res.Body)
			return nil, errMissing
		}
		tail := output.Tail{Secrets: s.credentials()}
		_, _ = io.Copy(&tail, res.Body)
		slog.WarnContext(ctx, "OpenCode request failed", "status", res.StatusCode, "body", tail.String())
		return nil, fmt.Errorf("opencode: HTTP %d", res.StatusCode)
	}
	return res.Body, nil
}

func (s *server) call(ctx context.Context, path string, body, result any) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	r, err := s.request(ctx, path, body)
	if err != nil {
		return err
	}
	defer r.Close()
	if result == nil {
		_, err = io.Copy(io.Discard, r)
	} else {
		err = json.NewDecoder(r).Decode(&struct {
			Data any `json:"data"`
		}{result})
	}
	if err != nil {
		return errors.New("invalid opencode response")
	}
	return nil
}

func (s *session) open(ctx context.Context, token, name string) (*bufio.Scanner, error) {
	// Keep reading deliveries while the child shuts down.
	stream, stop := context.WithCancel(context.WithoutCancel(ctx))
	go func() { <-s.exited; stop() }()
	r, err := s.request(stream, "event", nil)
	if err != nil {
		return nil, err
	}
	context.AfterFunc(stream, func() { _ = r.Close() })
	scan := bufio.NewScanner(r)
	scan.Buffer(make([]byte, 64<<10), 16<<20)
	var connected struct{ Type string }
	if json.Unmarshal(nextData(scan), &connected) != nil || connected.Type != "server.connected" {
		return nil, errors.New("opencode event stream did not connect")
	}
	body := map[string]any{}
	if name != "" {
		provider, model, _ := strings.Cut(name, "/")
		body["model"] = map[string]string{"providerID": provider, "id": model}
	}
	var info struct{ ID string }
	if token != "" {
		err = errMissing
		if sessionID.MatchString(token) {
			err = s.call(ctx, "session/"+token, nil, &info)
		}
		if errors.Is(err, errMissing) {
			slog.WarnContext(ctx, "Saved OpenCode session not found; starting a fresh session")
		} else if err != nil {
			return nil, err
		} else if info.ID != token {
			return nil, errors.New("unexpected opencode session ID")
		}
	}
	if info.ID == "" {
		body["location"] = map[string]string{"directory": s.workdir}
		if err := s.call(ctx, "session", body, &info); err != nil {
			return nil, err
		}
	} else if name != "" {
		if err := s.call(ctx, "session/"+token+"/model", body, nil); err != nil {
			return nil, err
		}
	}
	if !sessionID.MatchString(info.ID) {
		return nil, errors.New("invalid opencode session ID")
	}
	s.id = info.ID
	var jobs []job
	if err := s.call(ctx, "experimental/job", nil, &jobs); err != nil {
		return nil, err
	}
	for _, j := range jobs {
		s.updateJob(j)
	}
	return scan, nil
}

func nextData(scan *bufio.Scanner) []byte {
	for scan.Scan() {
		if data, ok := bytes.CutPrefix(scan.Bytes(), []byte("data:")); ok {
			return data
		}
	}
	return nil
}
