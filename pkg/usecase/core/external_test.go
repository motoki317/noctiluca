package core

import (
	"context"
	"testing"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/stretchr/testify/require"
)

type fakeExternal struct {
	running chan bool
	stopped chan bool
}

func (f *fakeExternal) Start(ctx context.Context, _ func()) error {
	f.running <- true
	<-ctx.Done()
	f.stopped <- true
	return nil
}

func (*fakeExternal) Shutdown(context.Context) error { return nil }

func TestExternalToolsRunBesideChat(t *testing.T) {
	external := &fakeExternal{running: make(chan bool, 1), stopped: make(chan bool, 1)}
	f := setup(t, Config{}, []Messaging{{Rules: map[domain.ConversationRef]domain.AcceptRule{"test:room": {Users: []string{"member"}}}}}, fixtureOptions{external: external})
	take(t, external.running)
	f.messaging.in <- message("test:room", "member", "hello")
	session := take(t, f.model.opened)
	require.Contains(t, take(t, session.inputs).Text, "hello")
	require.NoError(t, f.core.Shutdown(t.Context()))
	take(t, external.stopped)
}
