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

func (a *adapter) backfill(ctx context.Context, consume func(context.Context, domain.InboundEvent) error) error {
	conversations, err := a.history.ListConversations(ctx, a.name)
	if err != nil {
		a.warnLookup(ctx, "list traQ backfill conversations", err)
	}
	ref, err := a.DirectMessage(ctx, a.config.Owner)
	if err != nil {
		a.warnLookup(ctx, "resolve traQ direct message", err, "user_id", a.config.Owner)
	} else {
		conversations = append([]domain.Conversation{{Ref: ref, Direct: true}}, conversations...)
	}
	oldest := time.Now().Add(-backfillWindow)
	seen := make(map[domain.ConversationRef]bool)
	var retries retry.Budget
	for _, conversation := range conversations {
		if ctx.Err() != nil {
			return errReconnect
		}
		ref := conversation.Ref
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
		botInChannel := conversation.Direct
		if !conversation.Direct {
			var bots []sdk.BotUser
			err := retries.Do(ctx, transient, func() error {
				result, response, err := a.api.ChannelAPI.GetChannelBots(ctx, channel).Execute()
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
				a.warnLookup(ctx, "read traQ channel bots", err, "channel_id", channel)
			} else {
				botInChannel = slices.ContainsFunc(bots, func(bot sdk.BotUser) bool { return bot.BotUserId == a.self })
			}
		}
		var messages []sdk.Message
		err = retries.Do(ctx, transient, func() error {
			result, response, err := a.api.MessageAPI.GetMessages(ctx, channel).Since(since).Inclusive(true).Limit(backfillLimit).Order("desc").Execute()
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
			a.warnLookup(ctx, "backfill traQ messages", err, "channel_id", channel)
			continue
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
			if message.UserId == a.self || !validID(message.UserId) || !validID(message.Id) {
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
				a.warnLookup(ctx, "read traQ user", err, "channel_id", channel, "message_id", message.Id, "user_id", message.UserId)
				continue
			}
			event := domain.InboundEvent{SourceKey: a.name + ":m:" + message.Id, Kind: domain.InboundEventMessage, Conversation: ref, MessageRef: domain.NewConversationRef(a.name, channel, message.Id), Direct: conversation.Direct, Sender: user, Text: message.Content, MentionsMe: mentions, ReceivedAt: message.CreatedAt}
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

func transient(err error) bool {
	failure, ok := errors.AsType[*lookupError](err)
	return ok && retry.Transient(failure.status, err)
}
