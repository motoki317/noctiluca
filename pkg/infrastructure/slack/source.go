package slack

import (
	"cmp"
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"

	sdk "github.com/slack-go/slack"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/prompts"
)

func timestamp(value string) time.Time {
	seconds, fraction, _ := strings.Cut(value, ".")
	sec, err := strconv.ParseInt(seconds, 10, 64)
	if err != nil {
		return time.Time{}
	}
	nanos, err := strconv.ParseInt((fraction + "000000000")[:9], 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(sec, nanos)
}

var linkToken = regexp.MustCompile(`<(?:@[UW]|#[CG])[A-Z0-9_]+(?:\\?\|[^<>\n]*)?>`)

var labelEscape = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `\`, "&#92;", "\r", "&#13;", "\n", "&#10;")

type userIdentity struct {
	handle, display, real string
	deleted, bot          bool
}

func (u userIdentity) name() string { return cmp.Or(u.display, u.real, u.handle) }

func identity(user sdk.User) userIdentity {
	return userIdentity{handle: user.Name, display: user.Profile.DisplayName, real: user.RealName, deleted: user.Deleted, bot: user.IsBot}
}

func (a *adapter) fetchUser(ctx context.Context, id string) (userIdentity, error) {
	user, err := a.bot.GetUserInfoContext(ctx, id)
	if err != nil {
		return userIdentity{}, err
	}
	u := identity(*user)
	if u.name() != "" {
		a.usersMu.Lock()
		defer a.usersMu.Unlock()
		if a.users == nil {
			a.users = make(map[string]userIdentity)
		}
		a.users[id] = u
	}
	return u, nil
}

func (a *adapter) lookupUser(ctx context.Context, id string) (userIdentity, error) {
	a.usersMu.RLock()
	u, ok := a.users[id]
	a.usersMu.RUnlock()
	if ok {
		return u, nil
	}
	return a.fetchUser(ctx, id)
}

func (a *adapter) lookupName(ctx context.Context, id string) string {
	if id == "" {
		return ""
	}
	u, _ := a.lookupUser(ctx, id)
	return u.name()
}

func (a *adapter) userName(ctx context.Context, id string) string {
	return cmp.Or(a.lookupName(ctx, id), id)
}

func (a *adapter) mention(ctx context.Context, id string) string {
	if id == "" {
		return ""
	}
	return labeledLink("<@"+id, a.lookupName(ctx, id))
}

func labeledLink(prefix, name string) string {
	if name != "" {
		return prefix + "|" + labelEscape.Replace(name) + ">"
	}
	return prefix + ">"
}

func splitMention(token string) (id, label string, labeled bool) {
	id, label, labeled = strings.Cut(token[2:len(token)-1], "|")
	if plain, escaped := strings.CutSuffix(id, `\`); escaped {
		return plain, strings.ReplaceAll(label, `\|`, "|"), labeled
	}
	return id, label, labeled
}

func (a *adapter) RenderText(ctx context.Context, text string) string {
	if !strings.Contains(text, "<") {
		return text
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		row := strings.HasPrefix(line, "|") && strings.HasSuffix(line, "|")
		lines[i] = linkToken.ReplaceAllStringFunc(line, func(token string) string {
			id, _, _ := splitMention(token)
			var mention string
			if token[1] == '#' {
				name := a.channelName(ctx, id, "")
				if name == id {
					name = ""
				}
				mention = labeledLink("<#"+id, strings.TrimPrefix(name, "#"))
			} else {
				mention = a.mention(ctx, id)
			}
			if row {
				return tableCellEscapes.Replace(mention)
			}
			return mention
		})
	}
	return strings.Join(lines, "\n")
}

func (a *adapter) SourceInfo(ctx context.Context, event domain.InboundEvent, root bool) domain.SourceInfo {
	ref, sender := event.Conversation, event.Sender.ID
	channel, thread, err := a.destination(ref)
	if err != nil {
		return domain.SourceInfo{Conversation: string(ref), Sender: sender}
	}
	_, message, _ := a.destination(event.MessageRef)
	// A click refers to the post but must not replace it as the thread root in history.
	message = strings.TrimPrefix(message, choiceRefPrefix)
	info := domain.SourceInfo{Location: prompts.Render("slack-location", prompts.SlackLocation{Name: a.name, Channel: channel, Thread: thread, Message: message}), Sender: a.userName(ctx, sender), ThreadAt: timestamp(thread)}
	info.Conversation = a.channelName(ctx, channel, cmp.Or(info.Sender, channel))
	if root && thread != "" {
		info.ThreadText = a.rootText(ctx, channel, thread, nil)
	}
	return info
}

func (a *adapter) channelName(ctx context.Context, channel, dmFallback string) string {
	if name, ok := a.channelNames.Load(channel); ok {
		return name.(string)
	}
	params := &sdk.GetConversationInfoInput{ChannelID: channel}
	conversation, err := a.bot.GetConversationInfoContext(ctx, params)
	if a.needsUserToken(err) {
		conversation, err = a.reader.GetConversationInfoContext(ctx, params)
	}
	if err != nil {
		if strings.HasPrefix(channel, "D") {
			return cmp.Or(dmFallback, channel)
		}
		return channel
	}
	var name string
	if conversation.IsIM {
		name = a.lookupName(ctx, conversation.User)
		if name == "" && dmFallback != "" {
			return cmp.Or(conversation.User, channel)
		}
	} else if conversation.Name != "" {
		name = "#" + conversation.Name
	}
	if name != "" {
		a.channelNames.Store(channel, name)
		return name
	}
	return channel
}

func (a *adapter) rootText(ctx context.Context, channel, thread string, page []sdk.Message) string {
	for _, m := range page {
		if m.Timestamp == thread {
			return messageText(&m.Msg)
		}
	}
	messages, _, _, err := a.replies(ctx, &sdk.GetConversationRepliesParameters{ChannelID: channel, Timestamp: thread, Limit: 1})
	if err == nil && len(messages) > 0 && messages[0].Timestamp == thread {
		return messageText(&messages[0].Msg)
	}
	return ""
}
