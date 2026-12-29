package discord

import (
	"cmp"
	"context"
	"regexp"
	"strings"

	sdk "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"
)

var stripLabel = strings.NewReplacer("<", "", ">", "", "|", "", "\n", "", "\r", "")

func label(name string) string { return stripLabel.Replace(name) }

func mention(kind string, id snowflake.ID, name string) string {
	token := "<" + kind + id.String()
	if name = label(name); name != "" {
		token += "|" + name
	}
	return token + ">"
}

func display(user sdk.User, member *sdk.Member) string {
	if member != nil && member.Nick != nil && *member.Nick != "" {
		return *member.Nick
	}
	return cmp.Or(user.EffectiveName(), user.Username)
}

type nameKey struct {
	guild, id snowflake.ID
	kind      string
}

func (a *adapter) remember(m sdk.Message) {
	if m.WebhookID != nil || m.Author.ID == 0 {
		return
	}
	var guild snowflake.ID
	if m.GuildID != nil {
		guild = *m.GuildID
	}
	if name := display(m.Author, m.Member); name != "" {
		a.names.Store(nameKey{guild, m.Author.ID, "@"}, name)
	}
}

func (a *adapter) member(ctx context.Context, guild, id snowflake.ID) (*sdk.Member, error) {
	if guild != 0 {
		return a.api.GetMember(guild, id, rest.WithCtx(ctx))
	}
	u, err := a.api.GetUser(id, rest.WithCtx(ctx))
	if err != nil {
		return nil, err
	}
	return &sdk.Member{User: *u}, nil
}

func (a *adapter) lookup(ctx context.Context, k nameKey) string {
	if k.kind == "#" {
		if c, err := a.location(ctx, k.id); err == nil && c.guild == k.guild && !c.direct {
			return c.name
		}
		return ""
	}
	if value, ok := a.names.Load(k); ok {
		return value.(string)
	}
	var name string
	var err error
	switch k.kind {
	case "@&":
		if k.guild == 0 {
			return ""
		}
		var role *sdk.Role
		role, err = a.api.GetRole(k.guild, k.id, rest.WithCtx(ctx))
		if err == nil {
			name = role.Name
		}
	case "@":
		var member *sdk.Member
		member, err = a.member(ctx, k.guild, k.id)
		if err == nil {
			name = display(member.User, member)
		}
	}
	if name == "" && httpStatus(err) != 404 {
		return ""
	}
	value, _ := a.names.LoadOrStore(k, name)
	return value.(string)
}

func (a *adapter) author(ctx context.Context, guild snowflake.ID, m sdk.Message) string {
	if m.WebhookID != nil {
		return label(m.Author.Username) + " (webhook)"
	}
	if guild == 0 {
		return mention("@", m.Author.ID, display(m.Author, m.Member))
	}
	return mention("@", m.Author.ID, cmp.Or(a.lookup(ctx, nameKey{guild, m.Author.ID, "@"}), display(m.Author, m.Member)))
}

const mentionID = `<(@!?|@&|#)(\d+)`

var rawMention = regexp.MustCompile(mentionID + `>`)

func (a *adapter) render(ctx context.Context, guild snowflake.ID, text string) string {
	return rawMention.ReplaceAllStringFunc(text, func(token string) string {
		match := rawMention.FindStringSubmatch(token)
		id, err := parseID(match[2])
		if err != nil {
			return token
		}
		kind := strings.TrimSuffix(match[1], "!")
		if name := a.lookup(ctx, nameKey{guild, id, kind}); name != "" {
			return mention(kind, id, name)
		}
		return token
	})
}
