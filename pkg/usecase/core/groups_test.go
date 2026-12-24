package core

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/prompts"
)

type groupMessaging struct {
	*fakeMessaging
	groups func(context.Context, []string) (map[string][]string, error)
}

func (m *groupMessaging) UserGroups(ctx context.Context, ids []string) (map[string][]string, error) {
	return m.groups(ctx, ids)
}

func fixedGroups(groups map[string][]string) func(context.Context, []string) (map[string][]string, error) {
	return func(context.Context, []string) (map[string][]string, error) { return groups, nil }
}

func TestGroupRefreshKeepsSessionAndAcceptsNewUsers(t *testing.T) {
	type response struct {
		members []string
		err     error
	}
	synctest.Test(t, func(t *testing.T) {
		responses := make(chan response, 1)
		responses <- response{members: []string{"owner"}}
		calls := make(chan []string, 5)
		groups := func(_ context.Context, ids []string) (map[string][]string, error) {
			calls <- ids
			value := <-responses
			return map[string][]string{"group": value.members}, value.err
		}
		f := setup(t, Config{}, []Messaging{{Owner: "owner", Rules: map[domain.ConversationRef]domain.AcceptRule{"test:room": {Groups: []string{"group"}}}}}, fixtureOptions{groups: groups})
		require.Equal(t, []string{"group"}, take(t, calls))
		e := message("test:thread", "owner", "first")
		e.Parent = "test:room"
		f.messaging.in <- e
		s := take(t, f.model.opened)
		take(t, s.inputs)
		s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnFinished}
		synctest.Wait()

		responses <- response{err: errors.New("temporary outage")}
		time.Sleep(time.Hour)
		take(t, calls)
		synctest.Wait()
		f.messaging.in <- e
		take(t, s.inputs)

		responses <- response{members: []string{"owner", "member"}}
		time.Sleep(time.Hour)
		take(t, calls)
		synctest.Wait()
		e.Sender.ID = "member"
		f.messaging.in <- e
		take(t, s.inputs)
		require.True(t, f.hub.active(domain.MainSessionKey))
		require.Empty(t, f.hub.closed)
	})
}

func TestGroupUpdatesKeepSessionAndRejectRemovedUsers(t *testing.T) {
	f := setup(t, Config{}, []Messaging{{Owner: "owner", Rules: map[domain.ConversationRef]domain.AcceptRule{"test:room": {Groups: []string{"group"}}}}},
		fixtureOptions{groups: fixedGroups(map[string][]string{"group": {"owner", "member"}})})
	f.messaging.in <- message("test:room", "member", "first")
	s := take(t, f.model.opened)
	take(t, s.inputs)
	require.NoError(t, f.core.(*core).applyGroups(f.core.(*core).messaging.instances[0], map[string][]string{"group": {"owner"}}))
	require.Error(t, f.core.(*core).applyGroups(f.core.(*core).messaging.instances[0], map[string][]string{}))
	f.messaging.in <- message("test:room", "member", "denied after refresh")
	s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnFinished}
	f.messaging.in <- message("test:room", "owner", "still accepted")
	require.Contains(t, take(t, s.inputs).Text, "still accepted")
	require.True(t, f.hub.active(domain.MainSessionKey))
	select {
	case <-f.model.opened:
		t.Fatal("replaced the live session")
	default:
	}
	var count int
	require.NoError(t, f.db.QueryRowContext(t.Context(), "SELECT count(*) FROM events WHERE conversation='test:room'").Scan(&count))
	require.Equal(t, 3, count)
}

func TestEntryTrustRefreshAndRestore(t *testing.T) {
	f := setup(t, Config{}, []Messaging{{Owner: "owner", Trust: domain.AcceptRule{Groups: []string{"team"}}}},
		fixtureOptions{groups: fixedGroups(map[string][]string{"team": {"owner"}})})
	e := message("test:direct-thread", "owner", "first")
	e.Parent = "test:direct"
	e.Direct = true
	f.messaging.in <- e
	s := take(t, f.model.opened)
	require.Contains(t, take(t, s.inputs).Text, "first")
	require.NoError(t, f.core.(*core).applyGroups(f.core.(*core).messaging.instances[0], map[string][]string{"team": {"owner", "member"}}))
	e.Sender.ID = "member"
	e.Text = "accepted without restart"
	f.messaging.in <- e
	require.Contains(t, take(t, s.inputs).Text, "accepted without restart")
	require.NoError(t, s.Close())
	require.Equal(t, domain.MainSessionKey, take(t, f.hub.closed))
	item := domain.InboxItem{SessionKey: domain.MainSessionKey, Lane: domain.LaneConversation}
	item.SourceKey = "wake-test"
	item.ReadyAt = time.Now()
	item.Payload.Input.Text = "wake after close"
	resumed := take(t, f.model.opened)
	require.Equal(t, "resume-main", resumed.config.ResumeToken)
	require.Contains(t, take(t, resumed.inputs).Text, prompts.Render("interrupted", "model process exited"))
	_, err := f.core.(*core).inbox.Enqueue(t.Context(), item)
	require.NoError(t, err)
	f.core.(*core).reconciler.Notify()
	require.Contains(t, take(t, resumed.inputs).Text, "wake after close")
}

func TestFirstGroupLoadFailure(t *testing.T) {
	for _, permanent := range []bool{false, true} {
		t.Run(fmt.Sprintf("permanent=%t", permanent), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				groups := func(context.Context, []string) (map[string][]string, error) {
					if permanent || time.Since(start) < 20*time.Second {
						return nil, errors.New("unavailable")
					}
					return map[string][]string{"team": {"member"}}, nil
				}
				f := setup(t, Config{}, []Messaging{{Owner: "owner", Trust: domain.AcceptRule{Groups: []string{"team"}}}}, fixtureOptions{groups: groups})
				pending := message("test:room", "member", "pending from before the restart")
				id, err := f.core.(*core).inbox.Enqueue(t.Context(), domain.InboxItem{SourceKey: "pending", SessionKey: domain.MainSessionKey, Lane: domain.LaneConversation, ReadyAt: start,
					Payload: domain.InboxPayload{Event: &pending, Context: domain.SessionContext{Conversation: "test:room"}}})
				require.NoError(t, err)
				f.core.(*core).reconciler.Notify()

				sender := "member"
				if permanent {
					f.messaging.in <- message("test:room", "member", "unknown sender")
					sender = "owner"
				}
				f.messaging.in <- message("test:room", sender, "live message")
				require.LessOrEqual(t, time.Since(start), 61*time.Second)
				time.Sleep(10 * time.Minute)
				synctest.Wait()
				s := take(t, f.model.opened)
				var texts string
				for len(s.inputs) > 0 {
					texts += (<-s.inputs).Text
				}
				require.Contains(t, texts, "live message")
				var status domain.InboxStatus
				var attempts int
				var lastError string
				require.NoError(t, f.db.QueryRowContext(t.Context(), "SELECT status,attempts,last_error FROM inbox WHERE id=?", id).Scan(&status, &attempts, &lastError))
				require.Zero(t, attempts)
				require.Empty(t, lastError)
				if permanent {
					require.Equal(t, domain.InboxPending, status)
				} else {
					require.Equal(t, domain.InboxDone, status)
					require.Contains(t, texts, "pending from before the restart")
				}
			})
		})
	}
}

func TestGroupMessageAfterOfflineStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		online := time.Now().Add(time.Hour + time.Minute)
		groups := func(context.Context, []string) (map[string][]string, error) {
			if time.Now().Before(online) {
				return nil, errors.New("unreachable")
			}
			return map[string][]string{"team": {"member"}}, nil
		}
		f := setup(t, Config{}, []Messaging{{Owner: "owner", Trust: domain.AcceptRule{Groups: []string{"team"}}}}, fixtureOptions{groups: groups})
		time.Sleep(time.Until(online))
		f.messaging.in <- message("test:room", "member", "sent while offline")
		time.Sleep(time.Minute)
		synctest.Wait()
		s := take(t, f.model.opened)
		require.Contains(t, take(t, s.inputs).Text, "sent while offline")
	})
}

type droppingMessaging struct{ *groupMessaging }

func (m *droppingMessaging) Start(ctx context.Context, consume func(context.Context, domain.InboundEvent) error) error {
	connection, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return m.groupMessaging.Start(connection, consume)
}

func TestConnectionLossWhileGroupsAreUnknown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		fake := &fakeMessaging{in: make(chan domain.InboundEvent), out: make(chan domain.SentMessage, 10)}
		adapter := &droppingMessaging{&groupMessaging{fakeMessaging: fake, groups: func(context.Context, []string) (map[string][]string, error) {
			if time.Since(start) < 40*time.Second {
				return nil, errors.New("unavailable")
			}
			return map[string][]string{"team": {"member"}}, nil
		}}}
		f := setup(t, Config{}, []Messaging{{Name: "test", Adapter: adapter, Owner: "owner", Trust: domain.AcceptRule{Groups: []string{"team"}}}}, fixtureOptions{})
		e := message("test:room", "member", "read again after the reconnect")
		e.SourceKey = "same message"
		fake.in <- e
		fake.in <- e
		time.Sleep(20 * time.Second)
		synctest.Wait()
		s := take(t, f.model.opened)
		require.Contains(t, take(t, s.inputs).Text, e.Text)
	})
}
