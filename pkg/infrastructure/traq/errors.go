package traq

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/motoki317/noctiluca/pkg/util/neterr"
)

type lookupError struct {
	operation string
	status    int
	cause     error
	// Not in Error, because it can contain private text and errors are logged.
	toolMessage string
}

func (e *lookupError) Error() string {
	if e.status != 0 {
		return fmt.Sprintf("%s failed (HTTP %d)", e.operation, e.status)
	}
	if cause := neterr.Cause(e.cause); cause != nil {
		return fmt.Sprintf("%s: %s", e.operation, cause)
	}
	return e.operation + " failed"
}

func (e *lookupError) Unwrap() error { return e.cause }

func apiError(operation string, response *http.Response, err error) error {
	failure := &lookupError{operation: operation, cause: err}
	if response != nil {
		failure.status = response.StatusCode
		if failure.status >= 400 && failure.status < 500 && response.Body != nil {
			const maxBody = 64 << 10
			data, readErr := io.ReadAll(io.LimitReader(response.Body, maxBody+1))
			var body map[string]string
			if readErr == nil && len(data) <= maxBody && json.Unmarshal(data, &body) == nil && len(body) == 1 {
				failure.toolMessage = strings.Join(strings.Fields(body["message"]), " ")
			}
		}
	}
	return failure
}

func (a *adapter) warnLookup(ctx context.Context, operation string, err error, ids ...any) {
	if ctx.Err() != nil {
		return
	}
	status := 0
	var failure *lookupError
	if errors.As(err, &failure) {
		operation, status = failure.operation, failure.status
	}
	attrs := []any{"adapter", a.name, "operation", operation, "http_status", status}
	attrs = append(attrs, ids...)
	slog.WarnContext(ctx, "traQ input skipped", attrs...)
}
