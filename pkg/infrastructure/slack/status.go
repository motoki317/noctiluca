package slack

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	sdk "github.com/slack-go/slack"
)

// Serialize writes per channel so an older lease cannot set active after a newer one sets processing.
type channelStatuses struct {
	sync.Mutex
	leases map[statusKey]*statusLease
}

type statusLease struct {
	input  toolInput
	cancel context.CancelFunc
}

func (a *adapter) lockStatuses(channel string) *channelStatuses {
	value, _ := a.statuses.LoadOrStore(channel, &channelStatuses{leases: make(map[statusKey]*statusLease)})
	s := value.(*channelStatuses)
	s.Lock()
	return s
}

type statusKey struct {
	thread, timestamp string
}

func (in toolInput) statusKey() statusKey {
	if in.Thread != "" {
		return statusKey{thread: in.Thread}
	}
	return statusKey{timestamp: in.Timestamp}
}

func (a *adapter) setStatusReaction(in toolInput, remove bool) {
	if in.Thread != "" {
		return
	}
	in.Emoji = "eyes"
	in.Remove = remove
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	err := a.changeReaction(ctx, in)
	if err == nil {
		return
	}
	ignored := "already_reacted"
	if remove {
		ignored = "no_reaction"
	}
	if response, ok := errors.AsType[sdk.SlackErrorResponse](err); ok && response.Err == ignored {
		return
	}
	slog.WarnContext(ctx, "Slack status reaction failed", "remove", remove, "error", slackError("change Slack reaction failed", err))
}

// endStatus is needed because Slack keeps a session processing after the bot posts, until it times out after an hour.
func (a *adapter) endStatus(in toolInput) {
	if in.Thread == "" {
		a.setStatusReaction(in, true)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := a.writeStatus(ctx, in, sdk.AgentSessionStatusActive); err != nil {
		slog.WarnContext(ctx, "End Slack thread status failed", "error", err)
	}
}

func (a *adapter) posted(s *channelStatuses, thread string) {
	for key, lease := range s.leases {
		if key.thread == thread {
			lease.cancel()
			delete(s.leases, key)
			a.endStatus(lease.input)
		}
	}
}

func (a *adapter) setStatus(ctx context.Context, in toolInput) (any, error) {
	if in.Thread == "" && in.Timestamp == "" {
		return nil, errors.New("timestamp is required without thread_ts")
	}
	s := a.lockStatuses(in.Channel)
	defer s.Unlock()
	if in.Thread != "" {
		status := sdk.AgentSessionStatusProcessing
		if in.Remove {
			status = sdk.AgentSessionStatusActive
		}
		if err := a.writeStatus(ctx, in, status); err != nil {
			return nil, err
		}
	}
	key := in.statusKey()
	if old := s.leases[key]; old != nil {
		old.cancel()
		delete(s.leases, key)
		if in.Remove {
			a.setStatusReaction(old.input, true)
		}
	}
	if !in.Remove {
		lifetime, finish, err := a.life.Begin(context.Background())
		if err != nil {
			return nil, err
		}
		lifetime, cancel := context.WithTimeout(lifetime, time.Hour)
		lease := &statusLease{input: in, cancel: cancel}
		s.leases[key] = lease
		a.setStatusReaction(in, false)
		// Expiry and shutdown end the lease here. A post or a new set removes it from the map first.
		go func() {
			defer finish()
			defer cancel()
			<-lifetime.Done()
			s.Lock()
			defer s.Unlock()
			if s.leases[key] == lease {
				delete(s.leases, key)
				a.endStatus(lease.input)
			}
		}()
	}
	if in.Thread != "" && in.Title != "" {
		params := sdk.AgentSessionRenameParameters{ChannelID: in.Channel, ThreadTS: in.Thread, Title: in.Title}
		if _, err := a.bot.RenameAgentSessionContext(ctx, params); err != nil {
			slog.WarnContext(ctx, "Slack thread title failed", "error", slackError("rename Slack session failed", err))
		}
	}
	return map[string]bool{"ok": true}, nil
}

func (a *adapter) writeStatus(ctx context.Context, in toolInput, status string) error {
	params := sdk.AgentSessionSetStatusParameters{ChannelID: in.Channel, ThreadTS: in.Thread, Status: status}
	if _, err := a.bot.SetAgentSessionStatusContext(ctx, params); err != nil {
		return slackError("set Slack thread status failed", err)
	}
	return nil
}
