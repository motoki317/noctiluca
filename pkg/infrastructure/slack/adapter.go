package slack

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	sdk "github.com/slack-go/slack"
	"github.com/slack-go/slack/slackevents"
	"github.com/slack-go/slack/socketmode"
	"golang.org/x/sync/errgroup"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/util/lifecycle"
)

type Config struct {
	AppToken  string `mapstructure:"app_token"`
	BotToken  string `mapstructure:"bot_token"`
	UserToken string `mapstructure:"user_token"`
	Owner     string
}

var (
	_ domain.SourceInfoProvider    = (*adapter)(nil)
	_ domain.UserGroupProvider     = (*adapter)(nil)
	_ domain.DirectMessageProvider = (*adapter)(nil)
	_ domain.ConversationFilter    = (*adapter)(nil)
)

type adapter struct {
	ownerDMMu          sync.Mutex
	ownerDM            string
	name               string
	owner              string
	usersMu            sync.RWMutex
	listMu             sync.Mutex
	users              map[string]userIdentity
	listedAt           time.Time
	channelNames       sync.Map
	choiceLocks        sync.Map
	joinedThreads      sync.Map
	acceptConversation func(domain.ConversationRef) bool
	life               lifecycle.Group
	bot, reader        *sdk.Client
	history            domain.EventRepository
	selfUser, selfBot  string
	socketEvents       <-chan socketmode.Event
	runSocket          func(context.Context) error
	ack                func(context.Context, string, any) error
}

func New(name string, config Config, history domain.EventRepository, options ...sdk.Option) (domain.MessagingAdapter, error) {
	return newAdapter(name, config, history, options...)
}

func newAdapter(name string, config Config, history domain.EventRepository, options ...sdk.Option) (*adapter, error) {
	if !domain.ValidMessagingName(name) {
		return nil, errors.New("invalid messaging entry name")
	}
	if config.AppToken == "" || config.BotToken == "" {
		return nil, errors.New("app and bot tokens are required for Slack")
	}
	if history == nil {
		return nil, errors.New("history repository is required for Slack")
	}
	// A stalled response would hold the serial event loop. Unlike http.Client.Timeout, this leaves file transfers unlimited.
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 30 * time.Second
	options = append([]sdk.Option{sdk.OptionHTTPClient(&http.Client{Transport: transport})}, options...)
	botOptions := append(slices.Clone(options), sdk.OptionAppLevelToken(config.AppToken))
	bot := sdk.New(config.BotToken, botOptions...)
	reader := bot
	if config.UserToken != "" {
		reader = sdk.New(config.UserToken, options...)
	}
	socket := socketmode.New(bot)
	return &adapter{name: name, owner: config.Owner, bot: bot, reader: reader, history: history, socketEvents: socket.Events, runSocket: socket.RunContext, ack: socket.AckCtx}, nil
}

func (a *adapter) Start(ctx context.Context, consume func(context.Context, domain.InboundEvent) error) error {
	ctx, finish, beginErr := a.life.Begin(ctx)
	if beginErr != nil {
		return beginErr
	}
	defer finish()

	auth, err := a.bot.AuthTestContext(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return errors.New("bot authentication failed for Slack")
	}
	a.selfUser, a.selfBot = auth.UserID, auth.BotID
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		defer cancel()
		err := a.runSocket(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			return errors.New("socket mode connection failed for Slack")
		}
		return nil
	})
	// A slow Web API request must not delay the next interactive acknowledgment.
	events := make(chan socketmode.Event, cap(a.socketEvents))
	g.Go(func() error {
		defer close(events)
		for {
			select {
			case <-ctx.Done():
				return nil
			case e, ok := <-a.socketEvents:
				if !ok {
					return nil
				}
				switch e.Type {
				case socketmode.EventTypeInteractive:
					a.acknowledge(ctx, e.Request)
				case socketmode.EventTypeConnectionError:
					// The SDK doubles its backoff up to 5 minutes, so these warnings cannot flood the log.
					if failure, ok := e.Data.(*sdk.ConnectionErrorEvent); ok && ctx.Err() == nil {
						slog.WarnContext(ctx, "Slack connection failed; retrying", "messaging", a.name, "attempt", failure.Attempt,
							"retry_in", failure.Backoff, "error", slackError("connect to Slack", failure.ErrorObj))
					}
				}
				select {
				case events <- e:
				case <-ctx.Done():
					return nil
				}
			}
		}
	})
	g.Go(func() error {
		defer cancel()
		for e := range events {
			if ctx.Err() != nil {
				return nil
			}
			if e.Type == socketmode.EventTypeConnected {
				if err := a.backfill(ctx, a.backfillTargets(ctx), consume); err != nil {
					return err
				}
			}
			if e.Type == socketmode.EventTypeEventsAPI {
				if payload, ok := e.Data.(slackevents.EventsAPIEvent); ok {
					data := payload.InnerEvent.Data
					if msg, ok := data.(*slackevents.MessageEvent); ok && msg.SubType == sdk.MsgSubTypeChannelJoin && a.isSelf(msg.User, "") {
						ref := Conversation(a.name, msg.Channel, "")
						if target, ok := a.backfillTarget(ctx, ref, time.Now()); ok {
							consumeMention := func(ctx context.Context, event domain.InboundEvent) error {
								if !event.MentionsMe {
									return nil
								}
								return consume(ctx, event)
							}
							if err := a.backfill(ctx, []backfillTarget{target}, consumeMention); err != nil {
								return err
							}
						}
					} else if event, ok := a.inbound(ctx, data); ok {
						if callback, ok := payload.Data.(*slackevents.EventsAPICallbackEvent); ok && event.SourceKey == "" {
							event.SourceKey = a.name + ":" + callback.EventID
						}
						if event.SourceKey == "" || event.SourceKey == a.name+":" {
							if e.Request != nil {
								event.SourceKey = a.name + ":" + e.Request.EnvelopeID
							}
						}
						if err := consume(ctx, event); err != nil {
							return err
						}
					}
				}
			}
			if e.Type == socketmode.EventTypeInteractive {
				if callback, ok := e.Data.(sdk.InteractionCallback); ok {
					if err := a.choose(ctx, callback, consume); err != nil {
						return err
					}
				}
			} else {
				// Message retries need the ack after consume.
				a.acknowledge(ctx, e.Request)
			}
		}
		if ctx.Err() != nil {
			return nil
		}
		return errors.New("socket mode stream closed for Slack")
	})
	return g.Wait()
}

func (a *adapter) acknowledge(ctx context.Context, req *socketmode.Request) {
	if req != nil && req.EnvelopeID != "" {
		ackCtx, done := context.WithTimeout(ctx, 3*time.Second)
		err := a.ack(ackCtx, req.EnvelopeID, nil)
		done()
		if err != nil {
			slog.WarnContext(ctx, "Slack acknowledgment failed", "error", err)
		}
	}
}

func (a *adapter) UserGroups(ctx context.Context, ids []string) (map[string][]string, error) {
	groups := make(map[string][]string, len(ids))
	for _, id := range ids {
		// The bot token reads groups, because the user token need not have the usergroups:read scope.
		members, err := a.bot.GetUserGroupMembersContext(ctx, id)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, slackError(fmt.Sprintf("read Slack user group %q failed", id), err)
		}
		groups[id] = members
	}
	return groups, nil
}

func Conversation(name, channel, thread string) domain.ConversationRef {
	return domain.NewConversationRef(name, channel, thread)
}

func (a *adapter) destination(ref domain.ConversationRef) (string, string, error) {
	name, channel, thread, ok := domain.ParseConversationRef(ref)
	if !ok || name != a.name || channel == "" || strings.ContainsAny(channel, " \t\n\r") {
		return "", "", errors.New("invalid Slack conversation reference")
	}
	return channel, thread, nil
}

func (a *adapter) Send(ctx context.Context, ref domain.ConversationRef, message domain.OutboundMessage) (string, error) {
	return a.post(ctx, ref, sdk.MsgOptionMarkdownText(message.Text), false)
}

func postOptions(thread string, broadcast bool, content sdk.MsgOption) []sdk.MsgOption {
	options := []sdk.MsgOption{content, sdk.MsgOptionDisableLinkUnfurl(), sdk.MsgOptionDisableMediaUnfurl()}
	if thread != "" {
		options = append(options, sdk.MsgOptionTS(thread))
	}
	if broadcast {
		options = append(options, sdk.MsgOptionBroadcast())
	}
	return options
}

func (a *adapter) post(ctx context.Context, ref domain.ConversationRef, content sdk.MsgOption, broadcast bool) (string, error) {
	channel, thread, err := a.destination(ref)
	if err != nil {
		return "", err
	}
	if broadcast && thread == "" {
		return "", errors.New("broadcast requires a thread")
	}
	options := postOptions(thread, broadcast, content)
	_, id, err := a.bot.PostMessageContext(ctx, channel, options...)
	if err != nil {
		return "", slackError("post Slack message failed", err)
	}
	return id, nil
}

func (a *adapter) Shutdown(ctx context.Context) error { return a.life.Shutdown(ctx) }

func (a *adapter) DirectMessage(ctx context.Context, user string) (domain.ConversationRef, error) {
	channel, _, _, err := a.bot.OpenConversationContext(ctx, &sdk.OpenConversationParameters{Users: []string{user}})
	if err != nil {
		return "", errors.New("open owner direct message failed")
	}
	return Conversation(a.name, channel.ID, ""), nil
}

func (a *adapter) SetConversationFilter(accept func(domain.ConversationRef) bool) {
	a.acceptConversation = accept
}
