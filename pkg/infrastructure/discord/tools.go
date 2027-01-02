package discord

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	sdk "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/prompts"
)

type toolInput struct {
	Channel string   `json:"channel"`
	Thread  string   `json:"thread"`
	Message string   `json:"message"`
	Text    string   `json:"text"`
	Paths   []string `json:"paths"`
	Before  string   `json:"before"`
	Limit   int      `json:"limit"`
	Query   string   `json:"query"`
	Offset  int      `json:"offset"`
	FileRef string   `json:"file_ref"`
	Path    string   `json:"path"`
	Emoji   string   `json:"emoji"`
	Remove  bool     `json:"remove"`
}

func (a *adapter) ToolNotes(ownerDM string) string {
	return prompts.Render("discord", prompts.DiscordNotes{Name: a.name, OwnerDM: ownerDM})
}

func (a *adapter) Tools() []domain.Tool {
	tool := func(name string, handler func(context.Context, toolInput) (any, error)) domain.Tool {
		t := domain.Builtin("discord", name, nil)
		t.Name = a.name + "_" + t.Name
		schema := t.Arguments()
		t.Handler = func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(raw, &fields); err != nil {
				return nil, err
			}
			for key := range fields {
				if _, ok := schema.Properties[key]; !ok {
					return nil, fmt.Errorf("unknown argument %q", key)
				}
			}
			for _, key := range schema.Required {
				var value string
				if err := json.Unmarshal(fields[key], &value); err != nil || value == "" {
					return nil, fmt.Errorf("%s is required", key)
				}
			}
			var in toolInput
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			if fields["paths"] != nil && (len(in.Paths) == 0 || len(in.Paths) > 10) {
				return nil, errors.New("paths must contain 1 to 10 files")
			}
			for _, id := range []string{in.Channel, in.Thread, in.Message, in.Before} {
				if id != "" {
					if _, err := parseID(id); err != nil {
						return nil, err
					}
				}
			}
			if in.Limit == 0 {
				in.Limit = 20
			}
			if in.Limit < 1 || in.Limit > 100 {
				return nil, errors.New("limit must be between 1 and 100")
			}
			result, err := handler(ctx, in)
			if err != nil {
				return nil, toolError(err)
			}
			return json.Marshal(result)
		}
		return t
	}
	return []domain.Tool{
		tool("send", a.sendTool),
		tool("edit", a.edit),
		tool("read", a.read),
		tool("search", a.search),
		tool("react", a.react),
		tool("download_file", a.download),
	}
}

type messageView struct {
	Message            string              `json:"message"`
	MessageChannel     string              `json:"message_channel"`
	User               string              `json:"user"`
	Text               string              `json:"text"`
	Time               string              `json:"time"`
	ReplyTo            string              `json:"reply_to,omitempty"`
	ThreadMessageCount int                 `json:"thread_message_count,omitempty"`
	Reactions          []reactionView      `json:"reactions,omitempty"`
	Attachments        []domain.Attachment `json:"attachments,omitempty"`
}

type reactionView struct {
	Emoji string `json:"emoji"`
	Count int    `json:"count"`
}

func (a *adapter) view(ctx context.Context, guild snowflake.ID, m sdk.Message) messageView {
	v := messageView{Message: m.ID.String(), MessageChannel: m.ChannelID.String(), User: a.author(ctx, guild, m),
		Text: a.render(ctx, guild, messageText(m)),
		Time: m.CreatedAt.Local().Format(time.RFC3339), Attachments: a.attachments(m)}
	if ref := m.MessageReference; m.Type == sdk.MessageTypeReply && ref != nil && ref.MessageID != nil {
		v.ReplyTo = ref.MessageID.String()
	}
	if m.Thread != nil {
		v.ThreadMessageCount = m.Thread.MessageCount
	}
	for _, r := range m.Reactions {
		emoji := r.Emoji.Name
		if r.Emoji.ID != 0 {
			emoji = r.Emoji.Reaction()
		}
		if emoji != "" {
			v.Reactions = append(v.Reactions, reactionView{emoji, r.Count})
		}
	}
	return v
}

func (a *adapter) read(ctx context.Context, in toolInput) (any, error) {
	parent, _ := parseID(in.Channel)
	loc, _ := a.location(ctx, parent)
	result := map[string]any{"channel": in.Channel, "channel_name": loc.name}
	channel := parent
	if in.Thread != "" {
		channel, _ = parseID(in.Thread)
		result["thread"] = in.Thread
		root, err := a.api.GetMessage(parent, channel, rest.WithCtx(ctx))
		if err == nil {
			result["starter"] = []messageView{a.view(ctx, loc.guild, *root)}
		} else if !rest.IsJSONErrorCode(err, rest.JSONErrorCodeUnknownMessage) && httpStatus(err) != 403 {
			return nil, discordError("read Discord thread starter failed", err)
		}
		c, err := a.api.GetChannel(channel, rest.WithCtx(ctx))
		if rest.IsJSONErrorCode(err, rest.JSONErrorCodeUnknownChannel) && root != nil {
			result["messages"] = []messageView{}
			return result, nil
		}
		if err != nil {
			return nil, discordError("read Discord thread failed", err)
		}
		if _, _, err = threadTarget(c, parent); err != nil {
			return nil, err
		}
		result["thread_name"] = a.render(ctx, loc.guild, c.Name())
	}
	before, _ := parseID(in.Before)
	ms, err := a.api.GetMessages(channel, 0, before, 0, in.Limit, rest.WithCtx(ctx))
	if err != nil {
		return nil, discordError("read Discord history failed", err)
	}
	views := make([]messageView, 0, len(ms))
	var oldest snowflake.ID
	for _, m := range ms {
		if oldest == 0 || m.ID < oldest {
			oldest = m.ID
		}
		view := a.view(ctx, loc.guild, m)
		// Discord's own messages, such as a join, a pin, or the copy of a thread's starter, look like empty posts.
		if view.Text == "" && m.Type != sdk.MessageTypeDefault && m.Type != sdk.MessageTypeReply {
			continue
		}
		views = append(views, view)
	}
	result["messages"] = views
	result["next_before"] = ""
	if len(ms) == in.Limit {
		result["next_before"] = oldest.String()
	}
	return result, nil
}

type searchChannel struct {
	Channel     string `json:"channel"`
	ChannelName string `json:"channel_name"`
	Thread      string `json:"thread,omitempty"`
	Private     bool   `json:"private"`
}

func (a *adapter) searchChannels(ctx context.Context, guild snowflake.ID, threads []sdk.GuildThread) map[snowflake.ID]searchChannel {
	byID := make(map[snowflake.ID]searchChannel)
	channels, err := a.api.GetGuildChannels(guild, rest.WithCtx(ctx))
	if err == nil {
		everyone, err := a.api.GetRole(guild, guild, rest.WithCtx(ctx))
		for _, c := range channels {
			public := false
			if _, unknown := c.(sdk.UnknownChannel); err == nil && !unknown && everyone.ID == guild {
				overwrite, _ := c.PermissionOverwrites().Role(guild)
				public = everyone.Permissions.Remove(overwrite.Deny).Add(overwrite.Allow).Has(sdk.PermissionViewChannel)
			}
			byID[c.ID()] = searchChannel{Channel: c.ID().String(), ChannelName: label(c.Name()), Private: !public}
		}
	}
	for _, t := range threads {
		c := searchChannel{Thread: t.ID().String(), ChannelName: label(t.Name()), Private: true}
		if parent := t.ParentID(); parent != nil {
			c.Channel = parent.String()
			p, ok := byID[*parent]
			c.Private = !ok || p.Private || t.Type() != sdk.ChannelTypeGuildPublicThread && t.Type() != sdk.ChannelTypeGuildNewsThread
		}
		byID[t.ID()] = c
	}
	return byID
}

func (a *adapter) search(ctx context.Context, in toolInput) (any, error) {
	if in.Limit > 25 || in.Offset < 0 || in.Offset > 9975 || utf8.RuneCountInString(in.Query) > 1024 {
		return nil, errors.New("search requires limit 1–25, offset 0–9975, and query up to 1024 characters")
	}
	channel, _ := parseID(in.Channel)
	location, err := a.location(ctx, channel)
	if err != nil {
		return nil, discordError("resolve Discord search channel failed", err)
	}
	if location.direct || location.guild == 0 {
		return nil, errors.New("search requires a guild channel; DM channels cannot be searched")
	}
	// By default, Discord finds the words only in their order and close together. 100 is the largest distance.
	result, err := a.api.SearchGuildMessages(ctx, location.guild, sdk.GuildMessagesSearch{Content: in.Query, Slop: 100, Limit: in.Limit, Offset: in.Offset}, rest.WithCtx(ctx))
	if err != nil {
		return nil, discordError("search Discord guild failed", err)
	}
	type match struct {
		messageView
		searchChannel
	}
	matches := make([]match, 0, len(result.Messages))
	if len(result.Messages) > 0 {
		channels := a.searchChannels(ctx, location.guild, result.Threads)
		for _, m := range result.Messages {
			c, ok := channels[m.ChannelID]
			if !ok {
				c = searchChannel{Channel: m.ChannelID.String(), Private: true}
			}
			matches = append(matches, match{a.view(ctx, location.guild, m), c})
		}
	}
	return map[string]any{"messages": matches, "total": result.TotalResults}, nil
}

func (a *adapter) react(ctx context.Context, in toolInput) (any, error) {
	if !utf8.ValidString(in.Emoji) || strings.TrimSpace(in.Emoji) != in.Emoji {
		return nil, errors.New("invalid Discord emoji")
	}
	if name, id, custom := strings.Cut(in.Emoji, ":"); custom {
		if name == "" {
			return nil, errors.New("custom emoji requires name:id")
		}
		if _, err := parseID(id); err != nil {
			return nil, err
		}
	}
	channel, _ := parseID(in.Channel)
	message, _ := parseID(in.Message)
	react, operation := a.api.AddReaction, "add Discord reaction failed"
	if in.Remove {
		react, operation = a.api.RemoveOwnReaction, "remove Discord reaction failed"
	}
	if err := react(channel, message, url.PathEscape(in.Emoji), rest.WithCtx(ctx)); err != nil {
		return nil, discordError(operation, err)
	}
	return map[string]bool{"ok": true}, nil
}
