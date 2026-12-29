package slack

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	sdk "github.com/slack-go/slack"

	"github.com/motoki317/noctiluca/pkg/util/mention"
	"github.com/motoki317/noctiluca/prompts"
)

type person struct {
	id string
	userIdentity
}

func (p person) describe(handle bool) string {
	var names []string
	for _, name := range []string{p.display, p.real} {
		if name != "" && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	if p.handle != "" && (handle || len(names) == 0) && !slices.Contains(names, p.handle) {
		names = append(names, p.handle)
	}
	return p.id + " (" + strings.Join(names, " / ") + ")"
}

type resolvedMention struct {
	token string
	person
}
type mentions []resolvedMention

func (ms mentions) report(result map[string]any) map[string]any {
	if len(ms) > 0 {
		names := make([]string, 0, len(ms))
		for _, m := range ms {
			names = append(names, m.token+" → "+m.describe(false))
		}
		result["mentions"] = names
	}
	return result
}

type userLookupError struct{ error }

func (a *adapter) resolveID(ctx context.Context, token string) (person, error) {
	id, label, labeled := splitMention(token)
	u, err := a.fetchUser(ctx, id)
	p := person{id, u}
	if err != nil {
		if response, ok := errors.AsType[sdk.SlackErrorResponse](err); !ok || response.Err != "user_not_found" {
			return p, userLookupError{errors.New(prompts.Render("slack-lookup", token))}
		}
	}
	if u.name() == "" || u.deleted {
		return p, fmt.Errorf("cannot identify %s", token)
	}
	if labeled {
		label = html.UnescapeString(label)
		for _, n := range []string{u.handle, u.display, u.real} {
			if n != "" && strings.EqualFold(label, n) {
				return p, nil
			}
		}
		return p, fmt.Errorf("%s does not match %s", token, p.describe(true))
	}
	return p, nil
}

func (a *adapter) matchName(s string) (int, []person) {
	a.usersMu.RLock()
	defer a.usersMu.RUnlock()
	longest := 0
	var matches []person
	for id, u := range a.users {
		if u.deleted {
			continue
		}
		best := mention.Match(s, u.handle, u.display, u.real)
		if best > 0 {
			longest = max(longest, best)
			matches = append(matches, person{id, u})
		}
	}
	return longest, matches
}

const (
	listTTL = 10 * time.Minute
	missTTL = time.Minute
)

func (a *adapter) resolveName(ctx context.Context, s string) (int, []person, error) {
	a.listMu.Lock()
	defer a.listMu.Unlock()
	if age := time.Since(a.listedAt); age <= listTTL {
		n, ps := a.matchName(s)
		if n != 0 || age <= missTTL {
			return n, ps, nil
		}
	}
	users, err := a.bot.GetUsersContext(ctx, sdk.GetUsersOptionLimit(200))
	if err != nil {
		return 0, nil, slackError("could not load Slack users", err)
	}
	snapshot := make(map[string]userIdentity, len(users))
	for _, u := range users {
		snapshot[u.ID] = identity(u)
	}
	a.usersMu.Lock()
	a.users = snapshot
	a.usersMu.Unlock()
	a.listedAt = time.Now()
	n, ps := a.matchName(s)
	return n, ps, nil
}

func (a *adapter) matchChannel(s string) (int, string) {
	var longest int
	var channel string
	for id, name := range a.channels {
		n := mention.Match(s, name)
		if n > longest {
			longest, channel = n, id
		} else if n == longest {
			channel = ""
		}
	}
	return longest, channel
}

func (a *adapter) resolveChannel(ctx context.Context, s string) (int, string, error) {
	a.listMu.Lock()
	defer a.listMu.Unlock()
	if age := time.Since(a.channelsListedAt); age <= listTTL {
		n, id := a.matchChannel(s)
		if n != 0 || age <= missTTL {
			return n, id, nil
		}
	}
	params := sdk.GetConversationsParameters{Types: []string{"public_channel", "private_channel"}, ExcludeArchived: true, Limit: 200}
	channels := make(map[string]string)
	for {
		page, cursor, err := a.bot.GetConversationsContext(ctx, &params)
		if err != nil {
			return 0, "", slackError("could not load Slack channels", err)
		}
		for _, c := range page {
			channels[c.ID] = c.Name
		}
		if cursor == "" {
			break
		}
		params.Cursor = cursor
	}
	a.channels = channels
	a.channelsListedAt = time.Now()
	n, id := a.matchChannel(s)
	return n, id, nil
}

func wordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' }
func wordBytes(s string) int {
	for i, r := range s {
		if !wordRune(r) && !mention.DottedWord(s[i:]) && r != '/' {
			return i
		}
	}
	return len(s)
}

func codeBytes(text string, start int) int {
	s := text[start:]
	delim := s[0]
	n := 0
	for n < len(s) && s[n] == delim {
		n++
	}
	if n < 3 {
		return inlineCodeBytes(s, n)
	}
	line := strings.LastIndexByte(text[:start], '\n') + 1
	if start-line > 3 || strings.Trim(text[line:start], " ") != "" {
		return inlineCodeBytes(s, n)
	}
	header, _, _ := strings.Cut(s[n:], "\n")
	if delim == '`' && strings.ContainsRune(header, '`') {
		return inlineCodeBytes(s, n)
	}
	for i := n + len(header) + 1; i < len(s); {
		line, _, _ := strings.Cut(s[i:], "\n")
		i += len(line) + 1
		trimmed := strings.TrimLeft(line, " ")
		if len(line)-len(trimmed) <= 3 && strings.HasPrefix(trimmed, s[:n]) && strings.TrimRight(strings.TrimLeft(trimmed, string(delim)), " \t\r") == "" {
			return min(i, len(s))
		}
	}
	return len(s)
}

func inlineCodeBytes(s string, n int) int {
	if s[0] != '`' {
		return n
	}
	for i := n; i < len(s); {
		j := strings.IndexAny(s[i:], "`\r\n")
		if j < 0 {
			break
		}
		i += j
		if s[i] != '`' {
			if strings.HasPrefix(s[i:], "\r\n") {
				i++
			}
			i++
			next := strings.TrimLeft(s[i:], " \t")
			if strings.HasPrefix(next, "\n") || strings.HasPrefix(next, "\r") {
				break
			}
			continue
		}
		k := len(s[i:]) - len(strings.TrimLeft(s[i:], "`"))
		i += k
		if k == n {
			return i
		}
	}
	return n
}

func destinationBytes(s string) int {
	depth := 1
	for i := 2; i < len(s); i++ {
		switch s[i] {
		case ' ', '\t', '\n', '\r':
			return i
		case '\\':
			i++
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return 1
}

// urlBytes ends a URL where GFM would, and also at non-ASCII punctuation such as 、 and ）, which GFM keeps in the URL.
func urlBytes(s string) int {
	rest, ok := strings.CutPrefix(s, "https://")
	if !ok {
		if rest, ok = strings.CutPrefix(s, "http://"); !ok {
			return 0
		}
	}
	start := len(s) - len(rest)
	end := start
	for i, r := range rest {
		if unicode.IsSpace(r) || strings.ContainsRune("<>|", r) || r > unicode.MaxASCII && unicode.IsPunct(r) {
			break
		}
		end = start + i + utf8.RuneLen(r)
	}
	for end > start {
		if c := s[end-1]; strings.IndexByte("?!.,:*_~", c) < 0 && (c != ')' || strings.Count(s[:end], "(") >= strings.Count(s[:end], ")")) {
			break
		}
		end--
	}
	if end == start {
		return 0
	}
	return end
}

func (a *adapter) resolveAt(ctx context.Context, s string) (int, person, error) {
	rest := s[1:]
	for _, b := range []string{"here", "channel", "everyone"} {
		if strings.HasPrefix(rest, b) && mention.Boundary(rest[len(b):]) {
			return 1, person{}, nil
		}
	}
	r, _ := utf8.DecodeRuneInString(rest)
	if unicode.IsSpace(r) {
		return 1, person{}, nil
	}
	var p person
	matched, ps, err := a.resolveName(ctx, rest)
	if err != nil {
		return 0, person{}, err
	}
	n := 1 + matched
	switch len(ps) {
	case 0:
		if !wordRune(r) {
			return 1, person{}, nil
		}
		w := wordBytes(rest)
		n += w
		err = fmt.Errorf("unknown %s", s[:n])
	case 1:
		p = ps[0]
	default:
		var choices []string
		for _, v := range ps {
			choices = append(choices, v.describe(true))
		}
		slices.Sort(choices)
		err = fmt.Errorf("ambiguous %s: %s", s[:n], strings.Join(choices, ", "))
	}
	return n, p, err
}

func (a *adapter) resolveText(ctx context.Context, text string) (string, mentions, error) {
	var out strings.Builder
	var ms mentions
	var problems []string
	channelsFailed := false
	brackets := 0
	for i := 0; i < len(text); {
		s := text[i:]
		n := 1
		var p person
		var err error
		link := false
		switch s[0] {
		case 'h':
			// Slack links a bare URL only after whitespace or ASCII punctuation, so make each one an autolink.
			if brackets == 0 && (i == 0 || !mention.ASCIIWord(text[i-1])) {
				if size := urlBytes(s); size > 0 {
					n, link = size, true
				}
			}
		case '`', '~':
			n = codeBytes(text, i)
		case '\\':
			if len(s) > 1 && strings.ContainsRune("`~[]\\", rune(s[1])) {
				n = 2
			}
		case '[':
			brackets++
		case ']':
			if brackets > 0 {
				brackets--
				if strings.HasPrefix(s, "](") {
					n = destinationBytes(s)
				}
			}
		case '<':
			if end := strings.IndexAny(s[1:], "<>\n"); end >= 0 && s[1+end] == '>' {
				n = end + 2
				token := s[:n]
				if token[1] == '@' && linkToken.FindString(token) == token {
					p, err = a.resolveID(ctx, token)
					if _, failed := errors.AsType[userLookupError](err); failed {
						return "", nil, err
					}
				}
			}
		case '@', '#':
			if i+1 == len(text) {
				break
			}
			if i > 0 {
				prev := text[i-1]
				if mention.ASCIIWord(prev) || prev == '.' || prev == '/' || prev == ':' {
					break
				}
			}
			if s[0] == '#' {
				rest := s[1:]
				r, _ := utf8.DecodeRuneInString(rest)
				afterDigits := strings.TrimLeft(rest, "0123456789")
				if channelsFailed || brackets > 0 || !wordRune(r) || len(afterDigits) < len(rest) && mention.Boundary(afterDigits) {
					break
				}
				size, id, lookupErr := a.resolveChannel(ctx, rest)
				if lookupErr != nil {
					slog.WarnContext(ctx, "Slack channel lookup failed", "error", lookupErr)
					channelsFailed = true
				} else if id != "" {
					out.WriteString("<#" + id + ">")
					i += size + 1
					continue
				}
				break
			}
			n, p, err = a.resolveAt(ctx, s)
			if n == 0 {
				return "", nil, err
			}
		}
		if err != nil {
			problems = append(problems, err.Error())
		} else if p.id != "" {
			ms = append(ms, resolvedMention{s[:n], p})
			out.WriteString("<@" + p.id + ">")
		} else if link {
			out.WriteString("<" + s[:n] + ">")
		} else {
			out.WriteString(s[:n])
		}
		i += n
	}
	if len(problems) > 0 {
		return "", nil, errors.New(prompts.Render("slack-mention", strings.Join(problems, "; ")))
	}
	return out.String(), ms, nil
}

func (a *adapter) verifyParticipants(ctx context.Context, in toolInput, ms mentions) error {
	if in.Thread == "" || in.ConfirmMentions {
		return nil
	}
	pending := make(map[string]person)
	for _, m := range ms {
		if m.id != a.owner && m.id != a.selfUser {
			pending[m.id] = m.person
		}
	}
	params := sdk.GetConversationRepliesParameters{ChannelID: in.Channel, Timestamp: in.Thread, Limit: 100}
	var readErr error
	for len(pending) > 0 {
		page, _, cursor, err := a.replies(ctx, &params)
		if err != nil {
			readErr = err
			break
		}
		for _, m := range page {
			delete(pending, m.User)
		}
		if cursor == "" {
			break
		}
		params.Cursor = cursor
	}
	if len(pending) > 0 {
		var names []string
		for _, p := range pending {
			names = append(names, p.describe(true))
		}
		slices.Sort(names)
		confirmation := prompts.Confirmation{LookupFailed: readErr != nil, Names: strings.Join(names, ", ")}
		if response, ok := errors.AsType[sdk.SlackErrorResponse](readErr); ok {
			confirmation.Code = &response.Err
		}
		return errors.New(prompts.Render("slack-confirm", confirmation))
	}
	return nil
}
