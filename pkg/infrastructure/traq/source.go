package traq

import (
	"cmp"
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/prompts"
)

func sender(id, name, display string, bot bool) domain.Sender {
	kind := domain.SenderHuman
	if bot {
		kind = domain.SenderBot
	}
	if name != "" {
		display = cmp.Or(display, name) + " (@" + name + ")"
	}
	return domain.Sender{ID: id, DisplayName: cmp.Or(display, id), Kind: kind}
}

func (a *adapter) displayName(ctx context.Context, id string) string {
	user, err := a.lookupUser(ctx, id)
	if err != nil {
		return id
	}
	return user.DisplayName
}

func (a *adapter) lookupUser(ctx context.Context, id string) (domain.Sender, error) {
	if cached, ok := a.users.Load(id); ok {
		return cached.(domain.Sender), nil
	}
	result, response, err := a.api.UserAPI.GetUser(ctx, id).Execute()
	if err != nil {
		return domain.Sender{}, apiError("read traQ user", response, err)
	}
	user := sender(id, result.Name, result.DisplayName, result.Bot)
	a.users.Store(id, user)
	return user, nil
}

func (a *adapter) channelName(ctx context.Context, id string) string {
	if user, ok := a.direct.Load(id); ok && user.(string) != "" {
		return a.displayName(ctx, user.(string))
	}
	if cached, ok := a.channels.Load(id); ok {
		return cached.(string)
	}
	parts := []string{}
	seen := make(map[string]bool)
	for current := id; current != ""; {
		if seen[current] {
			return id
		}
		seen[current] = true
		channel, _, err := a.api.ChannelAPI.GetChannel(ctx, current).Execute()
		if err != nil || channel.Name == "" {
			return id
		}
		parts = append(parts, channel.Name)
		current = channel.GetParentId()
	}
	slices.Reverse(parts)
	name := "#" + strings.Join(parts, "/")
	a.channels.Store(id, name)
	return name
}

var embedPattern = regexp.MustCompile(`!\{(?:[^{}"\\]|"(?:[^"\\]|\\.)*")*\}`)

func parseEmbed(token string) embedded {
	var e embedded
	if json.Unmarshal([]byte(token[1:]), &e) != nil || !validID(e.ID) {
		return embedded{}
	}
	return e
}

func (a *adapter) renderMention(ctx context.Context, e embedded, token string) string {
	if e.Type == "user" {
		if user, err := a.lookupUser(ctx, e.ID); err == nil {
			return user.DisplayName
		}
	}
	return cmp.Or(e.Raw, token)
}

func (a *adapter) RenderText(ctx context.Context, text string) string {
	return embedPattern.ReplaceAllStringFunc(text, func(token string) string {
		e := parseEmbed(token)
		switch e.Type {
		case "user", "group":
			return a.renderMention(ctx, e, token)
		case "channel":
			name := a.channelName(ctx, e.ID)
			if name == e.ID {
				name = e.Raw
			}
			return name + " (" + e.ID + ")"
		}
		return token
	})
}

func (a *adapter) stampName(ctx context.Context, id string) (string, error) {
	if cached, ok := a.stamps.Load(id); ok {
		return cached.(string), nil
	}
	result, response, err := a.api.StampAPI.GetStamp(ctx, id).Execute()
	if err != nil {
		return "", apiError("read traQ stamp", response, err)
	}
	a.stamps.Store(id, result.Name)
	return result.Name, nil
}

func (a *adapter) SourceInfo(ctx context.Context, event domain.InboundEvent, root bool) domain.SourceInfo {
	ref, user := event.Conversation, event.Sender.ID
	info := domain.SourceInfo{Conversation: string(ref), Sender: user}
	channel, message, err := a.destination(ref)
	if err != nil {
		return info
	}
	_, messageID, _ := a.destination(event.MessageRef)
	info.Location = prompts.Render("traq-location", prompts.TraQLocation{Name: a.name, Channel: channel, Message: messageID})
	info.Conversation = a.channelName(ctx, channel)
	if user != "" {
		info.Sender = a.displayName(ctx, user)
	}
	if root && message != "" {
		if result, _, err := a.api.MessageAPI.GetMessage(ctx, message).Execute(); err == nil && result.ChannelId == channel {
			info.ThreadAt, info.ThreadText = result.CreatedAt, result.Content
		}
	}
	return info
}
