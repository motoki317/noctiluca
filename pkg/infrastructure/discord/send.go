package discord

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	sdk "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/prompts"
)

func New(name string, config Config, history domain.EventRepository) (domain.MessagingAdapter, error) {
	return newAdapter(name, config, history)
}

func (a *adapter) Send(ctx context.Context, ref domain.ConversationRef, message domain.OutboundMessage) (string, error) {
	sent, _, err := a.post(ctx, ref, message.Text, nil)
	if err != nil {
		return "", err
	}
	return sent[len(sent)-1].ID, nil
}

type sendResult struct {
	ChannelName string              `json:"channel_name,omitempty"`
	ThreadName  string              `json:"thread_name,omitempty"`
	IDs         []string            `json:"ids,omitempty"`
	Mentions    []string            `json:"mentions,omitempty"`
	Attachments []domain.Attachment `json:"attachments,omitempty"`
}

func (a *adapter) sendTool(ctx context.Context, in toolInput) (any, error) {
	if in.Text == "" && len(in.Paths) == 0 {
		return nil, errors.New("send requires text or paths")
	}
	text, mentions, err := a.resolveText(ctx, in.Channel, in.Text)
	if err != nil {
		return nil, err
	}
	var files []*sdk.File
	for _, path := range in.Paths {
		file, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		stat, err := file.Stat()
		if err != nil {
			return nil, err
		}
		if !stat.Mode().IsRegular() || stat.Size() == 0 {
			return nil, fmt.Errorf("%s: upload requires a nonempty regular file", path)
		}
		files = append(files, &sdk.File{Name: stat.Name(), Reader: file})
	}
	ref := domain.NewConversationRef(a.name, in.Channel, in.Thread)
	sent, thread, err := a.post(ctx, ref, text, files)
	result := sendResult{ThreadName: thread, Mentions: mentions}
	for _, part := range sent {
		result.IDs = append(result.IDs, part.ID)
		result.Attachments = append(result.Attachments, part.Message.Attachments...)
		if saveErr := a.history.SaveOutbound(ctx, part); saveErr != nil {
			err = errors.Join(err, fmt.Errorf("save Discord message %s to history: %w", part.ID, saveErr))
		}
	}
	if err != nil {
		if len(sent) > 0 {
			return nil, fmt.Errorf("%w. %s", err, prompts.Render("discord-partial", result.IDs))
		}
		return nil, err
	}
	id, _ := parseID(in.Channel)
	loc, _ := a.location(ctx, id)
	result.ChannelName = loc.name
	return result, nil
}

var userMentions = &sdk.AllowedMentions{Parse: []sdk.AllowedMentionType{sdk.AllowedMentionTypeUsers}}

func (a *adapter) post(ctx context.Context, ref domain.ConversationRef, text string, files []*sdk.File) ([]domain.SentMessage, string, error) {
	chunks, err := splitText(text)
	if err != nil {
		return nil, "", err
	}
	if len(chunks) == 0 {
		if len(files) == 0 {
			return nil, "", errors.New("message must contain text or a file")
		}
		chunks = []string{""}
	}
	target, thread, err := a.sendTarget(ctx, ref)
	if err != nil {
		return nil, "", err
	}
	var sent []domain.SentMessage
	for i, chunk := range chunks {
		api := a.api
		var attachments []*sdk.File
		if i == len(chunks)-1 && len(files) > 0 {
			api, attachments = a.files, files
		}
		created, err := api.CreateMessage(target, sdk.MessageCreate{Content: chunk, Files: attachments, Flags: sdk.MessageFlagSuppressEmbeds,
			AllowedMentions: userMentions}, rest.WithCtx(ctx))
		if err != nil {
			return sent, thread, discordError("send Discord message failed", err)
		}
		sent = append(sent, domain.SentMessage{ID: created.ID.String(), Conversation: ref, SentAt: time.Now(), Message: domain.OutboundMessage{Text: chunk, Attachments: a.attachments(*created)}})
	}
	return sent, thread, nil
}

func (a *adapter) sendTarget(ctx context.Context, ref domain.ConversationRef) (snowflake.ID, string, error) {
	channel, thread, err := a.destination(ref)
	if err != nil {
		return 0, "", err
	}
	if thread == 0 {
		return channel, "", nil
	}
	existing, err := a.api.GetChannel(thread, rest.WithCtx(ctx))
	if err == nil {
		return threadTarget(existing, channel)
	}
	if !rest.IsJSONErrorCode(err, rest.JSONErrorCodeUnknownChannel) {
		return 0, "", discordError("read Discord thread failed", err)
	}
	root, err := a.api.GetMessage(channel, thread, rest.WithCtx(ctx))
	if err != nil {
		return 0, "", discordError("read Discord thread starter failed", err)
	}
	created, err := a.api.CreateThreadFromMessage(channel, thread, sdk.ThreadCreateFromMessage{Name: threadName(*root, snowflake.ID(a.self.Load()))}, rest.WithCtx(ctx))
	if rest.IsJSONErrorCode(err, rest.JSONErrorCodeThreadAlreadyCreatedForMessage) {
		existing, err = a.api.GetChannel(thread, rest.WithCtx(ctx))
		if err == nil {
			return threadTarget(existing, channel)
		}
	}
	if err != nil {
		return 0, "", discordError("start Discord thread failed", err)
	}
	return created.ID(), created.Name(), nil
}

func threadTarget(channel sdk.Channel, parent snowflake.ID) (snowflake.ID, string, error) {
	thread, ok := channel.(sdk.GuildThread)
	if !ok || thread.ParentID() == nil || *thread.ParentID() != parent {
		return 0, "", errors.New("thread does not belong to the Discord parent channel")
	}
	return thread.ID(), thread.Name(), nil
}

func (a *adapter) edit(ctx context.Context, in toolInput) (any, error) {
	text, mentions, err := a.resolveText(ctx, in.Channel, in.Text)
	if err != nil {
		return nil, err
	}
	if textUnits(text) > messageLimit {
		return nil, fmt.Errorf("edited Discord messages cannot exceed %d characters after resolving names", messageLimit)
	}
	channel, _ := parseID(in.Channel)
	message, _ := parseID(in.Message)
	_, err = a.api.UpdateMessage(channel, message, sdk.MessageUpdate{Content: &text, AllowedMentions: userMentions}, rest.WithCtx(ctx))
	if err != nil {
		return nil, discordError("edit Discord message failed", err)
	}
	result := map[string]any{"ok": true}
	if len(mentions) > 0 {
		result["mentions"] = mentions
	}
	return result, nil
}
