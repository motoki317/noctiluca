package traq

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	sdk "github.com/traPtitech/go-traq"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/util/retry"
)

const (
	backfillWindow = 24 * time.Hour
	backfillLimit  = 200
)

type backfillTarget struct {
	channel string
	direct  bool
	since   time.Time
	until   time.Time
}

func (a *adapter) backfillTargets(ctx context.Context) []backfillTarget {
	conversations, err := a.history.ListConversations(ctx, a.name)
	if err != nil {
		a.warnLookup(ctx, "list traQ backfill conversations", err)
	}
	if a.config.Owner != "" {
		ref, err := a.DirectMessage(ctx, a.config.Owner)
		if err != nil {
			a.warnLookup(ctx, "resolve traQ direct message", err, "user_id", a.config.Owner)
		} else {
			conversations = append([]domain.Conversation{{Ref: ref, Direct: true}}, conversations...)
		}
	}
	now := time.Now()
	oldest := now.Add(-backfillWindow)
	targets := make([]backfillTarget, 0, len(conversations))
	seen := make(map[domain.ConversationRef]bool)
	for _, conversation := range conversations {
		ref := conversation.Ref
		if ctx.Err() != nil {
			break
		}
		if seen[ref] {
			continue
		}
		seen[ref] = true
		channel, _, err := a.destination(ref)
		if err != nil {
			a.warnLookup(ctx, "resolve traQ backfill conversation", err)
			continue
		}
		last, err := a.history.LatestMessageTime(ctx, ref)
		if err != nil {
			a.warnLookup(ctx, "read traQ backfill cursor", err, "channel_id", channel)
			continue
		}
		since := oldest
		if last.After(since) {
			since = last
		}
		targets = append(targets, backfillTarget{channel: channel, direct: conversation.Direct, since: since, until: now})
	}
	return targets
}

func transient(err error) bool {
	failure, ok := errors.AsType[*lookupError](err)
	return ok && retry.Transient(failure.status, err)
}

func (a *adapter) backfill(ctx context.Context, targets []backfillTarget, consume func(context.Context, domain.InboundEvent) error) error {
	var retries retry.Budget
	for _, target := range targets {
		if ctx.Err() != nil {
			return errReconnect
		}
		botInChannel := target.direct
		if !target.direct {
			var bots []sdk.BotUser
			err := retries.Do(ctx, transient, func() error {
				result, response, err := a.api.ChannelAPI.GetChannelBots(ctx, target.channel).Execute()
				if err != nil {
					return apiError("read traQ channel bots", response, err)
				}
				bots = result
				return nil
			})
			if err != nil {
				if ctx.Err() != nil {
					return errReconnect
				}
				a.warnLookup(ctx, "read traQ channel bots", err, "channel_id", target.channel)
			} else {
				botInChannel = slices.ContainsFunc(bots, func(bot sdk.BotUser) bool { return bot.BotUserId == a.self })
			}
		}
		var messages []sdk.Message
		err := retries.Do(ctx, transient, func() error {
			result, response, err := a.api.MessageAPI.GetMessages(ctx, target.channel).Since(target.since).Until(target.until).Inclusive(true).Limit(backfillLimit).Order("desc").Execute()
			if err != nil {
				return apiError("backfill traQ messages", response, err)
			}
			messages = result
			return nil
		})
		if err != nil {
			if ctx.Err() != nil {
				return errReconnect
			}
			a.warnLookup(ctx, "backfill traQ messages", err, "channel_id", target.channel)
			continue
		}
		if len(messages) > backfillLimit {
			messages = messages[:backfillLimit]
		}
		slices.SortFunc(messages, func(a, b sdk.Message) int {
			if order := a.CreatedAt.Compare(b.CreatedAt); order != 0 {
				return order
			}
			return cmp.Compare(a.Id, b.Id)
		})
		for _, message := range messages {
			if ctx.Err() != nil {
				return errReconnect
			}
			if message.UserId == a.self || !validID(message.UserId) || !validID(message.Id) || message.ChannelId != target.channel || message.CreatedAt.Before(target.since) || message.CreatedAt.After(target.until) {
				continue
			}
			mentions := a.mentions(message.Content, nil)
			if !botInChannel && !mentions {
				continue
			}
			var user domain.Sender
			err := retries.Do(ctx, transient, func() (err error) {
				user, err = a.lookupUser(ctx, message.UserId)
				return err
			})
			if err != nil {
				if ctx.Err() != nil {
					return errReconnect
				}
				a.warnLookup(ctx, "read traQ user", err, "channel_id", target.channel, "message_id", message.Id, "user_id", message.UserId)
				continue
			}
			event := domain.InboundEvent{SourceKey: a.name + ":m:" + message.Id, Kind: domain.InboundEventMessage, Conversation: Conversation(a.name, target.channel, ""), MessageRef: Conversation(a.name, target.channel, message.Id), Direct: target.direct, Sender: user, Text: message.Content, MentionsMe: mentions, ReceivedAt: message.CreatedAt}
			if ctx.Err() != nil {
				return errReconnect
			}
			if err := consume(ctx, event); err != nil {
				return err
			}
		}
	}
	return nil
}
