package discord

import (
	"errors"
	"iter"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	sdk "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"

	"github.com/motoki317/noctiluca/prompts"
)

const messageLimit = 2000

func threadName(root sdk.Message, self snowflake.ID) string {
	names := make(map[string]string, len(root.Mentions))
	for _, user := range root.Mentions {
		if user.ID != self {
			name := user.EffectiveName()
			if name == "" {
				name = user.Username
			}
			names[user.ID.String()] = "@" + name
		}
	}
	name, _, _ := strings.Cut(strings.TrimSpace(root.Content), "\n")
	name = sdk.MentionTypeRole.ReplaceAllString(name, "")
	name = sdk.MentionTypeChannel.ReplaceAllString(name, "")
	name = sdk.MentionTypeEmoji.ReplaceAllString(name, ":${1}:")
	name = sdk.MentionTypeUser.ReplaceAllStringFunc(name, func(mention string) string {
		return names[sdk.MentionTypeUser.FindStringSubmatch(mention)[1]]
	})
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return "Reply"
	}
	return strings.TrimSpace(name[:textPrefix(name, 100)])
}

func textUnits(text string) int {
	n := 0
	for _, r := range text {
		n++
		if r > 0xffff {
			n++
		}
	}
	return n
}

func textPrefix(text string, limit int) int {
	n := 0
	for i, r := range text {
		n++
		if r > 0xffff {
			n++
		}
		if n > limit {
			return i
		}
	}
	return len(text)
}

type codeFence struct{ marker, header string }

func (f codeFence) closing() string {
	if f.marker == "" {
		return ""
	}
	return "\n" + f.marker
}
func (f codeFence) opening() string {
	if f.marker == "" {
		return ""
	}
	return f.header + "\n"
}

func fenceAfter(f codeFence, line string) codeFence {
	trim := strings.TrimLeft(line, " ")
	if len(line)-len(trim) > 3 || len(trim) < 3 {
		return f
	}
	char := trim[0]
	if char != '`' && char != '~' {
		return f
	}
	n := 0
	for n < len(trim) && trim[n] == char {
		n++
	}
	if n < 3 {
		return f
	}
	rest := strings.TrimSpace(trim[n:])
	if f.marker != "" {
		if char == f.marker[0] && n >= len(f.marker) && rest == "" {
			return codeFence{}
		}
		return f
	}
	if char == '`' && strings.Contains(rest, "`") {
		return f
	}
	return codeFence{marker: trim[:n], header: strings.TrimRight(line, "\r\n")}
}

var indivisible = regexp.MustCompile(`^(?:` + mentionPattern + `|<a?:\w+:\d+>)`)

func splitText(text string) ([]string, error) {
	if !utf8.ValidString(text) {
		return nil, errors.New("message text must be valid UTF-8")
	}
	if text == "" {
		return nil, nil
	}
	var chunks []string
	var current strings.Builder
	fence := codeFence{}
	hasContent := false
	flush := func() {
		chunks = append(chunks, current.String()+fence.closing())
		current.Reset()
		current.WriteString(fence.opening())
		hasContent = false
	}
	lines := strings.SplitAfter(text, "\n")
	for i, line := range lines {
		if line == "" {
			continue
		}
		if i > 0 && strings.TrimSpace(lines[i-1]) == "" && fence.marker == "" && hasContent {
			paragraph := 0
			for _, next := range lines[i:] {
				paragraph += textUnits(next)
				if strings.TrimSpace(next) == "" {
					break
				}
			}
			if paragraph <= messageLimit && textUnits(current.String())+paragraph > messageLimit {
				flush()
			}
		}
		nextFence := fenceAfter(fence, line)
		if textUnits(current.String())+textUnits(line)+textUnits(nextFence.closing()) > messageLimit && hasContent && current.String() != fence.opening() {
			flush()
		}
		if textUnits(current.String())+textUnits(line)+textUnits(nextFence.closing()) <= messageLimit {
			current.WriteString(line)
			hasContent = true
			fence = nextFence
			continue
		}
		if nextFence != fence {
			return nil, errors.New("code fence header exceeds Discord's 2000-character message limit")
		}
		for line != "" {
			budget := messageLimit - textUnits(current.String()) - textUnits(fence.closing())
			n := textPrefix(line, budget)
			if start := strings.LastIndexByte(line[:n], '<'); n < len(line) && start >= 0 && start+len(indivisible.FindString(line[start:])) > n {
				n = start
			}
			for n > 0 && n < len(line) && splitsCodeFence(fence, line, n) {
				_, size := utf8.DecodeLastRuneInString(line[:n])
				n -= size
			}
			if n == 0 {
				return nil, errors.New("code fence leaves no room within Discord's 2000-character message limit")
			}
			current.WriteString(line[:n])
			hasContent = true
			line = line[n:]
			if line != "" {
				flush()
			}
		}
	}
	if hasContent {
		flush()
	}
	return chunks, nil
}

func splitsCodeFence(fence codeFence, line string, at int) bool {
	return fenceAfter(fence, line[:at]) != fence || fenceAfter(fence, line[at:]) != fence
}

func messageText(m sdk.Message) string {
	var parts []string
	add := func(content string, embeds []sdk.Embed, components iter.Seq[sdk.Component], stickers []sdk.MessageSticker) {
		parts = append(parts, content)
		parts = append(parts, embedText(embeds)...)
		for c := range components {
			if t, ok := c.(sdk.TextDisplayComponent); ok {
				parts = append(parts, t.Content)
			}
		}
		for _, s := range stickers {
			parts = append(parts, prompts.Render("discord-sticker", s.Name))
		}
	}
	add(m.Content, m.Embeds, m.AllComponents(), m.StickerItems)
	if m.Poll != nil && m.Poll.Question.Text != nil {
		parts = append(parts, prompts.Render("discord-poll", *m.Poll.Question.Text))
	}
	for _, snapshot := range m.MessageSnapshots {
		s := snapshot.Message
		add(s.Content, s.Embeds, s.AllComponents(), s.StickerItems)
	}
	return joinNonempty(parts, "\n")
}

func embedText(embeds []sdk.Embed) []string {
	var parts []string
	for _, embed := range embeds {
		// Embeds that apps write are always rich. Most other types are link previews.
		if embed.Type != sdk.EmbedTypeRich {
			continue
		}
		if embed.Author != nil {
			parts = append(parts, embed.Author.Name)
		}
		parts = append(parts, embed.Title, embed.Description)
		for _, field := range embed.Fields {
			parts = append(parts, joinNonempty([]string{field.Name, field.Value}, ": "))
		}
		if embed.Footer != nil {
			parts = append(parts, embed.Footer.Text)
		}
	}
	return parts
}

func joinNonempty(parts []string, separator string) string {
	return strings.Join(slices.DeleteFunc(parts, func(part string) bool { return part == "" }), separator)
}
