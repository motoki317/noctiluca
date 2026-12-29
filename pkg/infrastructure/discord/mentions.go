package discord

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	sdk "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"

	names "github.com/motoki317/noctiluca/pkg/util/mention"
	"github.com/motoki317/noctiluca/prompts"
)

func memberNames(m sdk.Member) []string {
	return []string{label(m.User.Username), label(m.User.EffectiveName()), label(display(m.User, &m))}
}

func (a *adapter) resolveUser(ctx context.Context, guild, id snowflake.ID, written string) (string, error) {
	m, err := a.member(ctx, guild, id)
	if err != nil {
		return "", discordError("read Discord user failed", err)
	}
	current := mention("@", id, display(m.User, m))
	for _, name := range memberNames(*m) {
		if name != "" && strings.EqualFold(name, written) {
			return current, nil
		}
	}
	return "", fmt.Errorf("name does not match %s", current)
}

func (a *adapter) resolveName(ctx context.Context, guild snowflake.ID, s string) (int, snowflake.ID, string, error) {
	n := 0
	for n < len(s) && (names.ASCIIWord(s[n]) || names.DottedWord(s[n:])) {
		n++
	}
	if n == 0 {
		_, n = utf8.DecodeRuneInString(s)
	}
	const limit = 1000
	members, err := a.api.SearchMembers(guild, s[:n], limit, rest.WithCtx(ctx))
	if err != nil {
		return 0, 0, "", fmt.Errorf("@%s: %w", mentionWord(s), discordError("search Discord members failed", err))
	}
	size := 0
	matched := make(map[snowflake.ID]string)
	match := func(id snowflake.ID, display string, written ...string) {
		if length := names.Match(s, written...); length > 0 {
			size, matched[id] = max(size, length), display
		}
	}
	// Discord does not search display names, but the model writes the names that inputs and reads showed.
	a.names.Range(func(key, value any) bool {
		if k := key.(nameKey); k.guild == guild && k.kind == "@" {
			match(k.id, value.(string), label(value.(string)))
		}
		return true
	})
	for _, m := range members {
		match(m.User.ID, display(m.User, &m), memberNames(m)...)
	}
	if len(members) == limit || len(matched) > 1 {
		var candidates []string
		for id, name := range matched {
			candidates = append(candidates, mention("@", id, name))
		}
		slices.Sort(candidates)
		return 0, 0, "", fmt.Errorf("ambiguous @%s: %s", mentionWord(s), strings.Join(candidates, ", "))
	}
	for id, name := range matched {
		return size, id, name, nil
	}
	r, _ := utf8.DecodeRuneInString(s)
	if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' {
		return 0, 0, "", nil
	}
	return 0, 0, "", fmt.Errorf("unknown @%s", mentionWord(s))
}

func mentionWord(s string) string {
	count := 0
	for i, r := range s {
		if count == 32 || unicode.IsSpace(r) {
			return s[:i]
		}
		count++
	}
	return s
}

func channelLink(channels []sdk.GuildChannel, s string) (string, int) {
	link, size := "#", 0
	for _, c := range channels {
		switch c.Type() {
		case sdk.ChannelTypeGuildText, sdk.ChannelTypeGuildNews, sdk.ChannelTypeGuildForum, sdk.ChannelTypeGuildMedia:
		default:
			continue
		}
		n := names.Match(s, label(c.Name()))
		if n > size {
			link, size = mention("#", c.ID(), ""), n
		} else if n == size {
			link = "#"
		}
	}
	if link == "#" {
		return link, 0
	}
	return link, size
}

const mentionPattern = mentionID + `(?:\|[^<>\r\n]*)?>`

// A URL ends at non-ASCII punctuation such as 、, but not at Japanese letters.
const urlPattern = `(?i:https?://)(?:[!-;=?-~]|[^\x00-\x7F\p{P}\p{Z}])+`

const linkPattern = `\[[^\[\]\n]*\]\((?:[^()\s]|\([^()\s]*\))*\)`

var tokenStart = regexp.MustCompile("`+|~~~+|" + urlPattern + `|` + linkPattern + `|` + mentionPattern + `|[@#]`)

func (a *adapter) resolveText(ctx context.Context, channel, text string) (string, []string, error) {
	var mentions, problems []string
	if !strings.ContainsAny(text, "@#") {
		return text, mentions, nil
	}
	id, _ := parseID(channel)
	loc, err := a.location(ctx, id)
	if err != nil {
		return "", nil, discordError("resolve Discord channel failed", err)
	}
	if !loc.direct && loc.guild == 0 {
		return "", nil, errors.New("unknown Discord server")
	}
	var channels []sdk.GuildChannel
	var out strings.Builder
	for pos := 0; pos < len(text); {
		index := tokenStart.FindStringIndex(text[pos:])
		if index == nil {
			out.WriteString(text[pos:])
			break
		}
		start, end := pos+index[0], pos+index[1]
		out.WriteString(text[pos:start])
		token := text[start:end]
		tail := text[end:]
		switch token[0] {
		case '`', '~':
			if i := strings.Index(tail, token); i >= 0 {
				end += i + len(token)
			} else if len(token) >= 3 {
				end = len(text)
			}
			token = text[start:end]
		case '<':
			bare, written, labeled := strings.Cut(token[:len(token)-1], "|")
			token = bare + ">"
			if strings.HasPrefix(bare, "<@") && !strings.HasPrefix(bare, "<@&") {
				if !labeled {
					mentions = append(mentions, a.render(ctx, loc.guild, token))
					break
				}
				user, err := parseID(strings.TrimPrefix(bare[2:], "!"))
				var name string
				if err == nil {
					name, err = a.resolveUser(ctx, loc.guild, user, written)
				}
				if err != nil {
					problems = append(problems, fmt.Sprintf("%s: %v", text[start:end], toolError(err)))
					break
				}
				mentions = append(mentions, name)
			}
		case '@', '#':
			r, _ := utf8.DecodeRuneInString(tail)
			if loc.direct || tail == "" || unicode.IsSpace(r) {
				break
			}
			if start > 0 && (names.ASCIIWord(text[start-1]) || strings.ContainsRune("./:\\", rune(text[start-1]))) {
				break
			}
			if token == "#" {
				if channels == nil {
					channels, err = a.api.GetGuildChannels(loc.guild, rest.WithCtx(ctx))
					if err != nil {
						slog.WarnContext(ctx, "Discord channel names not resolved", "adapter", a.name, "error", discordError("list Discord channels failed", err))
						channels = []sdk.GuildChannel{}
					}
				}
				var size int
				token, size = channelLink(channels, tail)
				end += size
				break
			}
			if names.Match(tail, "everyone", "here") != 0 {
				break
			}
			size, user, name, err := a.resolveName(ctx, loc.guild, tail)
			if err != nil {
				problems = append(problems, toolError(err).Error())
				break
			}
			if size == 0 {
				break
			}
			end += size
			token = mention("@", user, "")
			mentions = append(mentions, mention("@", user, name))
		}
		out.WriteString(token)
		pos = end
	}
	if len(problems) > 0 {
		return "", nil, errors.New(prompts.Render("discord-mention", strings.Join(problems, "; ")))
	}
	return out.String(), mentions, nil
}
