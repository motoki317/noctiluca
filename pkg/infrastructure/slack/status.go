package slack

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"time"

	sdk "github.com/slack-go/slack"
)

// Serialize writes per channel so a refresh cannot arrive after the post that clears it.
type channelStatuses struct {
	sync.Mutex
	leases map[statusKey]*statusLease
}

type statusLease struct {
	input   toolInput
	expires time.Time
	cancel  context.CancelFunc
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

func (a *adapter) posted(s *channelStatuses, thread string) {
	for key, lease := range s.leases {
		if key.thread == thread {
			lease.cancel()
			delete(s.leases, key)
			a.setStatusReaction(lease.input, true)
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
		if err := a.writeStatus(ctx, in); err != nil {
			return nil, err
		}
	}
	key := in.statusKey()
	if old := s.leases[key]; old != nil {
		old.cancel()
		delete(s.leases, key)
		if in.Status == "" {
			a.setStatusReaction(old.input, true)
		}
	}
	if in.Status != "" {
		lifetime, finish, err := a.life.Begin(context.Background())
		if err != nil {
			return nil, err
		}
		expires := time.Now().Add(time.Hour)
		lifetime, cancel := context.WithDeadline(lifetime, expires)
		lease := &statusLease{input: in, expires: expires, cancel: cancel}
		s.leases[key] = lease
		a.setStatusReaction(in, false)
		go func() {
			defer finish()
			defer cancel()
			a.refreshStatus(lifetime, s, key, lease)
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

func (a *adapter) refreshStatus(ctx context.Context, s *channelStatuses, key statusKey, lease *statusLease) {
	var ticks <-chan time.Time
	if key.thread != "" {
		ticker := time.NewTicker(90 * time.Second)
		defer ticker.Stop()
		ticks = ticker.C
	}
	for {
		select {
		case <-ctx.Done():
		case <-ticks:
		}
		s.Lock()
		expired := !time.Now().Before(lease.expires)
		if ctx.Err() != nil || expired {
			if s.leases[key] == lease {
				delete(s.leases, key)
				if expired {
					a.setStatusReaction(lease.input, true)
				}
			}
			s.Unlock()
			return
		}
		refresh, stop := context.WithTimeout(ctx, 15*time.Second)
		err := a.writeStatus(refresh, lease.input)
		stop()
		s.Unlock()
		if err != nil {
			slog.WarnContext(ctx, "Refresh Slack thread status failed", "error", err)
		}
	}
}

func (a *adapter) updateStatus(ctx context.Context, in toolInput) (any, error) {
	if in.Thread == "" {
		return nil, errors.New("update_status requires thread_ts")
	}
	if in.Status == "" {
		return nil, errors.New("only set_status can clear a status")
	}
	s := a.lockStatuses(in.Channel)
	defer s.Unlock()
	lease := s.leases[in.statusKey()]
	if lease == nil || !time.Now().Before(lease.expires) {
		return nil, errors.New("no active status in this thread")
	}
	if err := a.writeStatus(ctx, in); err != nil {
		return nil, err
	}
	lease.input.Status = in.Status
	return map[string]bool{"ok": true}, nil
}

func (a *adapter) writeStatus(ctx context.Context, in toolInput) error {
	params := sdk.AssistantThreadsSetStatusParameters{ChannelID: in.Channel, ThreadTS: in.Thread, Status: in.Status}
	if in.Status != "" {
		// slack-go joins with commas, so send a JSON array to keep commas inside a single loading message.
		loadingMessages, _ := json.Marshal([]string{in.Status})
		params.LoadingMessages = []string{string(loadingMessages)}
	}
	if err := a.bot.SetAssistantThreadsStatusContext(ctx, params); err != nil {
		return slackError("set Slack thread status failed", err)
	}
	return nil
}
