package neterr

import (
	"context"
	"errors"
	"net"
)

// Cause omits the request URL, which can contain credentials.
func Cause(err error) error {
	if connection, ok := errors.AsType[*net.OpError](err); ok {
		return connection
	}
	for _, cause := range []error{context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, cause) {
			return cause
		}
	}
	if network, ok := errors.AsType[net.Error](err); ok && network.Timeout() {
		return errors.New("network timeout")
	}
	return nil
}
