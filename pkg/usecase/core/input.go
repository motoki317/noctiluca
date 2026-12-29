package core

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/util/output"
	"github.com/motoki317/noctiluca/prompts"
)

func (c *core) prepare(ctx context.Context, item domain.InboxItem) (domain.UserInput, error) {
	event := item.Payload.Event
	if event == nil {
		return formatInput(item, domain.InputContext{}, domain.SourceInfo{}, "", time.Local), nil
	}
	instance, err := c.messaging.resolve(event.Conversation)
	if err != nil {
		return domain.UserInput{}, fmt.Errorf("%w: %w", domain.ErrRejected, err)
	}
	c.mu.Lock()
	accepted := c.accepted(*event)
	groupsPending := instance.groupsPending
	c.mu.Unlock()
	if !accepted && groupsPending {
		return domain.UserInput{}, fmt.Errorf("%w: user group members are unknown", domain.ErrDeferred)
	}
	if !accepted {
		return domain.UserInput{}, fmt.Errorf("%w: conversation no longer accepts this sender", domain.ErrRejected)
	}
	history, err := c.events.InputContext(ctx, domain.MainSessionKey, event.Conversation, event.ReceivedAt)
	if err != nil {
		return domain.UserInput{}, fmt.Errorf("%w: input context: %w", domain.ErrPersistence, err)
	}
	var info domain.SourceInfo
	if provider, ok := instance.config.Adapter.(domain.SourceInfoProvider); ok {
		info = provider.SourceInfo(ctx, *event, history.Root == nil)
	}
	if history.Root != nil {
		info.ThreadText = history.Root.Text
		if info.ThreadAt.IsZero() && history.Root.Kind == domain.InboundEventMessage {
			info.ThreadAt = history.Root.ReceivedAt
		}
	}
	if renderer, ok := instance.config.Adapter.(domain.TextRenderer); ok {
		rendered := *event
		rendered.Text = renderer.RenderText(ctx, event.Text)
		item.Payload.Event = &rendered
		info.ThreadText = renderer.RenderText(ctx, info.ThreadText)
	}
	input := formatInput(item, history, info, instance.config.Owner, time.Local)
	if len(event.Attachments) > 0 {
		refs, err := json.Marshal(event.Attachments)
		if err != nil {
			return domain.UserInput{}, err
		}
		input.Text += "\n\n" + prompts.Render("attachments", string(refs))
	}
	return input, nil
}

func formatInput(item domain.InboxItem, history domain.InputContext, info domain.SourceInfo, owner string, location *time.Location) domain.UserInput {
	input := item.Payload.Input
	if external := item.Payload.External; external != nil {
		input.Text = prompts.Render("event", prompts.Input{Name: external.Name, Time: item.ReadyAt.In(location).Format(prompts.ClockLayout), Truncated: external.Truncated, Body: input.Text})
		return input
	}
	event := item.Payload.Event
	if event == nil {
		if item.Lane == domain.LaneTask {
			input.Text = prompts.Render("schedule", prompts.Input{Name: item.Payload.Context.TaskName, Time: item.ReadyAt.In(location).Format(prompts.ClockLayout), Body: input.Text})
		}
		return input
	}
	channelRef, conversation, direct := channel(*event), event.Conversation, event.Direct
	at, sender := event.ReceivedAt, event.Sender.DisplayName
	if sender == "" {
		sender = event.Sender.ID
	}
	if info.Sender != "" && (info.Sender != event.Sender.ID || event.Sender.DisplayName == "") {
		sender = info.Sender
	}
	where := info.Conversation
	if where == "" {
		where = string(channelRef)
	}
	chat := prompts.Chat{
		Direct: direct, Where: where, Thread: conversation != "" && conversation != channelRef,
		RootDeleted: history.Root != nil && history.Root.Deleted, Broadcast: event.AlsoInChannel,
		Sender: sender, Owner: event.Sender.ID == owner, Mentioned: event.MentionsMe, Time: at.In(location).Format(prompts.ClockLayout),
		Edited: event.Kind == domain.InboundEventMessageEdited, Deleted: event.Deleted, Reaction: event.Kind == domain.InboundEventReaction,
		ReplyInThread: conversation != channelRef, Location: info.Location, Body: event.Text,
	}
	if !info.ThreadAt.IsZero() {
		chat.ThreadAt = info.ThreadAt.In(location).Format(prompts.ClockLayout)
	}
	if info.ThreadText != "" {
		chat.QuotedRoot = strconv.Quote(output.Excerpt(info.ThreadText))
	}
	if history.LastReply.After(at) {
		chat.LastReply = history.LastReply.In(location).Format(prompts.ClockLayout)
	}
	return domain.UserInput{Text: prompts.Render("chat", chat), SentDuringTurn: history.Running && chat.LastReply == ""}
}
