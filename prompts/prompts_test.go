package prompts_test

import (
	"encoding/json"
	"io/fs"
	"path"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/claude"
	"github.com/motoki317/noctiluca/pkg/infrastructure/discord"
	"github.com/motoki317/noctiluca/pkg/infrastructure/repository"
	"github.com/motoki317/noctiluca/pkg/infrastructure/slack"
	"github.com/motoki317/noctiluca/pkg/infrastructure/traq"
	"github.com/motoki317/noctiluca/pkg/usecase/core"
	"github.com/motoki317/noctiluca/prompts"
)

type catalog struct {
	domain.ToolHub
	paths []string
}

func (c *catalog) SetSource(source string, tools []domain.Tool) error {
	provider := strings.TrimPrefix(source, "messaging:")
	for _, tool := range tools {
		name := tool.Name
		if provider != "core" {
			name = strings.TrimPrefix(name, provider+"_")
		}
		c.paths = append(c.paths, "tools/"+provider+"/"+name+".json")
	}
	return nil
}

func TestRegisteredToolsMatchFiles(t *testing.T) {
	events := repository.NewEventRepository(nil)
	s := slack.New("slack", slack.Config{AppToken: "app", BotToken: "bot"}, events)
	d, err := discord.New("discord", discord.Config{Token: "bot", Owner: "1"}, events)
	require.NoError(t, err)
	q := traq.New("traq", traq.Config{Origin: "https://example.org", AccessToken: "bot"}, events)
	hub := &catalog{}
	entries := []core.Messaging{
		{Name: "slack", Adapter: s},
		{Name: "discord", Adapter: d},
		{Name: "traq", Adapter: q},
	}
	_, err = core.New(core.Config{}, entries, claude.New(nil), hub, events,
		repository.NewSessionRepository(nil), repository.NewScheduleRepository(nil),
		nil, nil, nil, repository.NewInboxRepository(nil))
	require.NoError(t, err)
	files, err := fs.Glob(prompts.Files, "tools/*/*.json")
	require.NoError(t, err)
	require.ElementsMatch(t, files, hub.paths)
}

func TestToolFieldsHaveDescriptions(t *testing.T) {
	files, err := fs.Glob(prompts.Files, "tools/*/*.json")
	require.NoError(t, err)
	for _, file := range files {
		raw, err := fs.ReadFile(prompts.Files, file)
		require.NoError(t, err)
		var tool struct {
			InputSchema struct {
				Properties map[string]struct{ Description string }
			}
		}
		require.NoError(t, json.Unmarshal(raw, &tool))
		for field, schema := range tool.InputSchema.Properties {
			require.NotEmpty(t, schema.Description, "%s: %s", file, field)
		}
	}
}

func TestTemplateFields(t *testing.T) {
	samples := map[string][]any{
		"session":          {prompts.Command{}},
		"messaging":        {prompts.File{}},
		"pi":               {prompts.Command{}},
		"freehand":         {prompts.Command{}},
		"memory":           {prompts.Memory{}, prompts.Memory{Remote: true, Files: []prompts.File{{}}}},
		"slack":            {prompts.SlackNotes{OwnerDM: "dm"}},
		"discord":          {prompts.DiscordNotes{OwnerDM: "dm"}},
		"traq":             {prompts.TraQNotes{OwnerDM: "dm"}},
		"slack-location":   {prompts.SlackLocation{}},
		"slack-reaction":   {prompts.SlackReaction{}},
		"discord-location": {prompts.DiscordLocation{}},
		"discord-mention":  {"problem"},
		"discord-partial":  {[]string{"1"}},
		"discord-sticker":  {"wave"},
		"discord-poll":     {"Lunch?"},
		"discord-reply":    {prompts.DiscordReply{}},
		"discord-reaction": {prompts.DiscordReaction{}},
		"traq-location":    {prompts.TraQLocation{}},
		"traq-reaction":    {prompts.TraQReaction{}},
		"slack-click":      {prompts.Click{}},
		"slack-confirm":    {prompts.Confirmation{}, prompts.Confirmation{LookupFailed: true, Code: new(string)}},
		"slack-limit":      {1},
		"slack-lookup":     {"user"},
		"slack-mention":    {"problem"},
		"traq-mention":     {"@unknown"},
		"chat": {
			prompts.Chat{},
			prompts.Chat{Direct: true, Thread: true, ThreadAt: "time", QuotedRoot: "text", Broadcast: true, Owner: true, Mentioned: true, Edited: true, LastReply: "time", Location: "location"},
			prompts.Chat{Thread: true, RootDeleted: true, Edited: true, Deleted: true, Reaction: true, LastReply: "time", ReplyInThread: true},
		},
		"attachments":          {"[]"},
		"event":                {prompts.Input{Truncated: true}},
		"schedule":             {prompts.Input{}},
		"watch":                {prompts.Watch{}, prompts.Watch{Interrupted: true}, prompts.Watch{Error: "error"}},
		"watch-cut":            {1},
		"context":              {prompts.Context{}},
		"interrupted":          {"reason"},
		"continuation":         {false, true},
		"retry":                {"reason"},
		"mcp-busy":             {"tool"},
		"mcp-omitted":          {"image image/png"},
		"mcp-connecting":       {"server"},
		"mcp-unreachable":      {"tool"},
		"mcp-unsupported":      {"tool"},
		"mcp-form-unavailable": {"tool"},
		"mcp-form-encoding":    {"tool"},
		"mcp-form":             {prompts.Form{}},
		"tool-search":          {0, 1},
	}
	files, err := fs.Glob(prompts.Files, "*/*.md")
	require.NoError(t, err)
	for _, file := range files {
		name := strings.TrimSuffix(path.Base(file), ".md")
		t.Run(name, func(t *testing.T) {
			inputs := samples[name]
			if inputs == nil {
				inputs = []any{nil}
			}
			for _, input := range inputs {
				prompts.Render(name, input)
			}
		})
	}
}
