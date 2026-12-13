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
	threads map[string]*statusLease
}

type statusLease struct {
	input   toolInput
	expires time.Time
	cancel  context.CancelFunc
}

func (a *adapter) lockStatuses(channel string) *channelStatuses {
	value, _ := a.statuses.LoadOrStore(channel, &channelStatuses{threads: make(map[string]*statusLease)})
	s := value.(*channelStatuses)
	s.Lock()
	return s
}

func (in toolInput) topLevel() bool {
	return in.Timestamp != "" && in.Thread == in.Timestamp
}

func (a *adapter) setStatusReaction(in toolInput, remove bool) {
	if !in.topLevel() {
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
	for ts, lease := range s.threads {
		if thread == ts || (thread == "" && lease.input.topLevel()) {
			lease.cancel()
			delete(s.threads, ts)
			a.setStatusReaction(lease.input, true)
		}
	}
}

func (a *adapter) setStatus(ctx context.Context, in toolInput) (any, error) {
	s := a.lockStatuses(in.Channel)
	defer s.Unlock()
	if err := a.writeStatus(ctx, in); err != nil {
		return nil, err
	}
	if old := s.threads[in.Thread]; old != nil {
		old.cancel()
		delete(s.threads, in.Thread)
		if in.Timestamp == "" {
			in.Timestamp = old.input.Timestamp
		}
		if in.Status == "" || !in.topLevel() {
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
		s.threads[in.Thread] = lease
		a.setStatusReaction(in, false)
		go func() {
			defer finish()
			defer cancel()
			a.refreshStatus(lifetime, s, lease)
		}()
	}
	if in.Title != "" {
		params := sdk.AgentSessionRenameParameters{ChannelID: in.Channel, ThreadTS: in.Thread, Title: in.Title}
		if _, err := a.bot.RenameAgentSessionContext(ctx, params); err != nil {
			slog.WarnContext(ctx, "Slack thread title failed", "error", slackError("rename Slack session failed", err))
		}
	}
	return map[string]bool{"ok": true}, nil
}

func (a *adapter) refreshStatus(ctx context.Context, s *channelStatuses, lease *statusLease) {
	ticker := time.NewTicker(90 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
		s.Lock()
		expired := !time.Now().Before(lease.expires)
		if ctx.Err() != nil || expired {
			if s.threads[lease.input.Thread] == lease {
				delete(s.threads, lease.input.Thread)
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
	if in.Status == "" {
		return nil, errors.New("only set_status can clear a status")
	}
	s := a.lockStatuses(in.Channel)
	defer s.Unlock()
	lease := s.threads[in.Thread]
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
