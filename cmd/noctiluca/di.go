package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"

	sdk "github.com/slack-go/slack"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/agy"
	"github.com/motoki317/noctiluca/pkg/infrastructure/claude"
	"github.com/motoki317/noctiluca/pkg/infrastructure/codex"
	"github.com/motoki317/noctiluca/pkg/infrastructure/discord"
	"github.com/motoki317/noctiluca/pkg/infrastructure/freehand"
	"github.com/motoki317/noctiluca/pkg/infrastructure/mcpclient"
	"github.com/motoki317/noctiluca/pkg/infrastructure/memory"
	"github.com/motoki317/noctiluca/pkg/infrastructure/opencode"
	"github.com/motoki317/noctiluca/pkg/infrastructure/pi"
	"github.com/motoki317/noctiluca/pkg/infrastructure/repository"
	"github.com/motoki317/noctiluca/pkg/infrastructure/slack"
	"github.com/motoki317/noctiluca/pkg/infrastructure/traq"
	"github.com/motoki317/noctiluca/pkg/usecase/core"
	"github.com/motoki317/noctiluca/pkg/usecase/toolhub"
)

type application struct {
	core      domain.Core
	db        *sql.DB
	closeOnce sync.Once
	closeErr  error
}

func newApplication(ctx context.Context, config Config, logger *slog.Logger, slackOptions ...sdk.Option) (_ *application, result error) {
	run, err := config.prepareRun()
	if err != nil {
		return nil, err
	}
	if err := ensureModelCLI(ctx, config); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(config.Model.Workdir, 0700); err != nil {
		return nil, err
	}
	if err := os.Chmod(config.Model.Workdir, 0700); err != nil {
		return nil, err
	}
	db, err := repository.New(ctx, config.Database)
	if err != nil {
		return nil, err
	}
	defer func() {
		if result != nil {
			result = errors.Join(result, db.Close())
		}
	}()
	var model domain.ModelAdapter
	switch config.Model.Type {
	case "agy":
		model = agy.New(config.Model.Command, config.Model.Name)
	case "codex":
		model = codex.New(config.Model.Command, config.Model.Daybreak)
	case "opencode":
		model = opencode.New(config.Model.Command, config.Model.Name)
	case "pi":
		model = pi.New(config.Model.Command)
	case "freehand":
		model = freehand.New(config.Model.Command)
	default:
		model = claude.New(config.Model.Command)
	}
	hub, err := toolhub.New()
	if err != nil {
		return nil, err
	}
	defer func() {
		if result != nil {
			stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			result = errors.Join(result, hub.Shutdown(stopCtx))
		}
	}()
	store, err := memory.New(ctx, memory.Config{Path: config.Memory.Dir})
	if err != nil {
		return nil, err
	}
	events := repository.NewEventRepository(db)
	messaging := make([]core.Messaging, 0, len(config.Messaging))
	for i, instance := range config.Messaging {
		trust := instance.rule()
		rules := make(map[domain.ConversationRef]domain.AcceptRule, len(instance.Overrides))
		for _, override := range instance.Overrides {
			rules[domain.NewConversationRef(instance.Name, override.ID, "")] = override.rule(instance)
		}
		var adapter domain.MessagingAdapter
		switch instance.Type {
		case "slack":
			slackConfig := run.tokens[i].Slack
			slackConfig.Owner = instance.Owner
			adapter = slack.New(instance.Name, slackConfig, events, slackOptions...)
		case "discord":
			adapter, err = discord.New(instance.Name, discord.Config{Token: run.tokens[i].DiscordToken, Owner: instance.Owner, NeedGroups: needsGroups(trust, rules)}, events)
		case "traq":
			adapter = traq.New(instance.Name, traq.Config{Origin: instance.TraQ.Origin, AccessToken: run.tokens[i].TraQAccessToken, Owner: instance.Owner}, events)
		}
		if err != nil {
			return nil, fmt.Errorf("messaging.%s: %w", instance.Name, err)
		}
		defer func() {
			if result != nil {
				stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				result = errors.Join(result, adapter.Shutdown(stopCtx))
			}
		}()
		messaging = append(messaging, core.Messaging{Name: instance.Name, Adapter: adapter, Owner: instance.Owner, Rules: rules,
			Trust: trust})
	}
	external, err := mcpclient.New(config.mcpServerConfigs(), repository.NewOAuthTokenRepository(db), repository.NewInboxRepository(db), hub, logger)
	if err != nil {
		return nil, err
	}

	if !config.Heartbeat.Enabled {
		if err := repository.NewScheduleRepository(db).Delete(ctx, domain.HeartbeatSchedule); err != nil {
			return nil, err
		}
	}
	agent, err := core.New(core.Config{
		Workdir:      config.Model.Workdir,
		Jobs:         run.jobs,
		EventsListen: config.Events.Listen, EventsToken: run.eventsToken,
	}, messaging, model, hub, events, repository.NewSessionRepository(db),
		repository.NewScheduleRepository(db), repository.NewWatchRepository(db), external, store, repository.NewInboxRepository(db))
	if err != nil {
		return nil, err
	}
	return &application{core: agent, db: db}, nil
}

func needsGroups(entry domain.AcceptRule, overrides map[domain.ConversationRef]domain.AcceptRule) bool {
	if len(entry.Groups) > 0 {
		return true
	}
	for _, rule := range overrides {
		if len(rule.Groups) > 0 {
			return true
		}
	}
	return false
}

func (a *application) Start(ctx context.Context) (result error) {
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		result = errors.Join(result, a.Shutdown(shutdownCtx))
	}()
	return a.core.Start(ctx)
}

func (a *application) Shutdown(ctx context.Context) error {
	if err := a.core.Shutdown(ctx); err != nil {
		return err
	}
	a.closeOnce.Do(func() { a.closeErr = a.db.Close() })
	return a.closeErr
}
