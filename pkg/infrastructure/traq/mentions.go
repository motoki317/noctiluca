// Mention patterns and code boundaries adapted from traPtitech/traQ's
// utils/message/replacer.go (MIT). See THIRD_PARTY_NOTICES.md.
package traq

import (
	"context"
	"errors"
	"regexp"
	"regexp/syntax"
	"strings"

	"github.com/motoki317/noctiluca/prompts"
)

var (
	mentionPattern = regexp.MustCompile(`:?[@＠][^\s@＠]{0,31}[^\s@＠:]`)
	userPrefix     = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,32}`)
	inlineCode     = regexp.MustCompile("`[^`]*`|\\$[^`$]*\\$|[`$]")
)

func mentionNames(text string) []string {
	var names []string
	var fence string
	for line := range strings.SplitSeq(text, "\n") {
		switch {
		case fence != "":
			if !strings.HasPrefix(line, fence) {
				continue
			}
			fence = ""
		case strings.HasPrefix(line, "```"):
			fence = line[:len(line)-len(strings.TrimLeft(line, "`"))]
			continue
		case strings.HasPrefix(line, "$$"):
			fence = "$$"
			continue
		}
		for _, plain := range inlineCode.Split(line, -1) {
			for _, match := range mentionPattern.FindAllStringIndex(plain, -1) {
				start := match[0]
				// Do not reject email addresses. traQ can still embed a known username in one.
				if plain[start] == ':' || start > 0 && syntax.IsWordChar(rune(plain[start-1])) {
					continue
				}
				names = append(names, plain[start:match[1]])
			}
		}
	}
	return names
}

func (a *adapter) checkMentions(ctx context.Context, text string) error {
	users := map[string]bool{}
	var groups map[string]bool
	var unknown []string
	for _, token := range mentionNames(text) {
		raw := strings.TrimLeft(token, "@＠")
		name := strings.ToLower(raw)
		prefix := strings.ToLower(userPrefix.FindString(raw))
		if prefix != "" {
			if _, checked := users[prefix]; !checked {
				matches, response, err := a.api.UserAPI.GetUsers(ctx).Name(prefix).Execute()
				if err != nil {
					return apiError("resolve traQ user", response, err)
				}
				users[prefix] = len(matches) == 1 && strings.EqualFold(matches[0].Name, prefix)
			}
			if users[prefix] {
				continue
			}
		}
		if groups == nil {
			list, response, err := a.api.GroupAPI.GetUserGroups(ctx).Execute()
			if err != nil {
				return apiError("resolve traQ group", response, err)
			}
			groups = make(map[string]bool, len(list))
			for _, g := range list {
				groups[strings.ToLower(g.Name)] = true
			}
		}
		if !groups[name] {
			unknown = append(unknown, token)
		}
	}
	if len(unknown) > 0 {
		return errors.New(prompts.Render("traq-mention", strings.Join(unknown, ", ")))
	}
	return nil
}

func (a *adapter) reportMentions(ctx context.Context, result map[string]any, content string) {
	var mentions []string
	for _, token := range embedPattern.FindAllString(content, -1) {
		e := parseEmbed(token)
		if e.Type == "user" || e.Type == "group" {
			mentions = append(mentions, a.renderMention(ctx, e, token))
		}
	}
	if len(mentions) > 0 {
		result["mentions"] = mentions
	}
}
