package discord

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	sdk "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/gateway"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/util/lifecycle"
	"github.com/motoki317/noctiluca/pkg/util/neterr"
)

type Config struct {
	Token      string
	Owner      string
	NeedGroups bool
}

var (
	_ domain.SourceInfoProvider    = (*adapter)(nil)
	_ domain.UserGroupProvider     = (*adapter)(nil)
	_ domain.DirectMessageProvider = (*adapter)(nil)
	_ domain.ConversationFilter    = (*adapter)(nil)
)

type adapter struct {
	ownerID            snowflake.ID
	name               string
	config             Config
	history            domain.EventRepository
	client             rest.Client
	api                rest.Rest
	files              rest.Rest
	life               lifecycle.Group
	failures           atomic.Int32
	names              sync.Map
	locationsMu        sync.Mutex
	locations          map[snowflake.ID]channelLocation
	joinedThreads      map[snowflake.ID]bool
	self               atomic.Uint64
	closeOnce          sync.Once
	createGateway      gateway.CreateFunc
	acceptConversation func(domain.ConversationRef) bool
}

func newAdapter(name string, config Config, history domain.EventRepository, options ...rest.ClientConfigOpt) (*adapter, error) {
	ownerID, err := ParseOwnerID(config.Owner)
	if err != nil {
		return nil, err
	}
	logger := disgoLogger()
	options = append(options, rest.WithLogger(logger), rest.WithRateLimiterConfigOpts(rest.WithRateLimiterLogger(logger)))
	client := rest.NewClient(config.Token, options...)
	transport := http.DefaultTransport.(*http.Transport).Clone()
	// On a slow link, the kernel can still be sending upload bytes when this timeout starts.
	transport.ResponseHeaderTimeout = 2 * time.Minute
	files := rest.NewClient(config.Token, append(options, rest.WithHTTPClient(&http.Client{Transport: transport}), rest.WithRateLimiter(client.RateLimiter()))...)
	return &adapter{ownerID: ownerID, name: name, config: config, history: history, client: client, api: rest.New(client), files: rest.New(files), createGateway: gateway.New,
		locations: make(map[snowflake.ID]channelLocation), joinedThreads: make(map[snowflake.ID]bool)}, nil
}

func (a *adapter) Start(ctx context.Context, consume func(context.Context, domain.InboundEvent) error) (result error) {
	ctx, finish, err := a.life.Begin(ctx)
	if err != nil {
		return err
	}
	defer finish()
	lifetimeCtx := ctx
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if failures := a.failures.Load(); failures > 0 {
		delay := min(time.Second<<min(failures-1, 9), 5*time.Minute)
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	defer func() {
		if result != nil && lifetimeCtx.Err() == nil {
			a.failures.Store(min(a.failures.Load()+1, 10))
		}
	}()
	var connectedAt atomic.Pointer[time.Time]
	connected := make(chan struct{}, 1)
	events := eventQueue{ready: make(chan struct{}, 1)}
	closed := make(chan struct{}, 1)
	options := []gateway.ConfigOpt{gateway.WithIntents(gateway.IntentGuilds, gateway.IntentGuildMessages, gateway.IntentGuildMessageReactions,
		gateway.IntentDirectMessages, gateway.IntentDirectMessageReactions, gateway.IntentMessageContent)}
	if a.config.NeedGroups {
		options = append(options, gateway.WithIntents(gateway.IntentGuildMembers))
	}
	logger := disgoLogger()
	options = append(options, gateway.WithLogger(logger), gateway.WithRateLimiterConfigOpts(gateway.WithRateLimiterLogger(logger)))
	g := a.createGateway(a.config.Token, func(_ gateway.Gateway, _ gateway.EventType, _ int, event gateway.EventData) {
		if ctx.Err() != nil {
			return
		}
		switch event.(type) {
		case gateway.EventReady, gateway.EventResumed:
			at := time.Now()
			connectedAt.Store(&at)
			select {
			case connected <- struct{}{}:
			default:
			}
		}
		switch event.(type) {
		case gateway.EventReady, gateway.EventResumed, gateway.EventMessageCreate, gateway.EventMessageUpdate, gateway.EventMessageDelete, gateway.EventMessageDeleteBulk, gateway.EventMessageReactionAdd:
			events.push(event)
		}
	}, func(gateway.Gateway, error) {
		select {
		case closed <- struct{}{}:
		default:
		}
	}, options...)
	gatewayClosed := make(chan struct{})
	closeGateway := func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer closeCancel()
		g.Close(closeCtx)
		close(gatewayClosed)
	}
	defer func() { cancel(); <-gatewayClosed }()
	if err := g.Open(ctx); err != nil {
		closeGateway()
		if ctx.Err() != nil {
			return nil
		}
		return errors.New("connect Discord gateway failed")
	}
	at := time.Now()
	connectedAt.CompareAndSwap(nil, &at)
	context.AfterFunc(ctx, closeGateway)
	observed := make(chan struct{})
	go func() {
		defer close(observed)
		a.resetFailuresWhenStable(ctx, g, &connectedAt, connected)
	}()
	defer func() { cancel(); <-observed }()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-closed:
			if ctx.Err() != nil {
				return nil
			}
			return errors.New("gateway closed for Discord")
		case <-events.ready:
			for _, event := range events.take() {
				if ctx.Err() != nil {
					return nil
				}
				if err := a.dispatch(ctx, event, consume); err != nil {
					if ctx.Err() != nil {
						return nil
					}
					return err
				}
			}
		}
	}
}

func (a *adapter) resetFailuresWhenStable(ctx context.Context, g gateway.Gateway, connectedAt *atomic.Pointer[time.Time], connected <-chan struct{}) {
	const stableFor = 10 * time.Minute
	timer := time.NewTimer(max(0, stableFor-time.Since(*connectedAt.Load())))
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-connected:
		case <-timer.C:
			at := connectedAt.Load()
			// Disgo reconnects by itself and calls the close handler only when it gives up.
			if time.Since(*at) >= stableFor && g.Status() == gateway.StatusReady && connectedAt.Load() == at {
				a.failures.Store(0)
				return
			}
		}
		if remaining := stableFor - time.Since(*connectedAt.Load()); remaining > 0 {
			timer.Reset(remaining)
		}
	}
}

func (a *adapter) Shutdown(ctx context.Context) error {
	if err := a.life.Shutdown(ctx); err != nil {
		return err
	}
	a.closeOnce.Do(func() { a.client.Close(ctx) })
	return nil
}

func ParseOwnerID(value string) (snowflake.ID, error) {
	id, err := parseID(value)
	if err != nil {
		return 0, errors.New("invalid Discord owner ID")
	}
	return id, nil
}

func parseID(value string) (snowflake.ID, error) {
	id, err := snowflake.Parse(value)
	if err != nil || id == 0 || id.String() != value {
		return 0, errors.New("expected a Discord numeric ID")
	}
	return id, nil
}

func (a *adapter) destination(ref domain.ConversationRef) (snowflake.ID, snowflake.ID, error) {
	name, channelID, threadID, ok := domain.ParseConversationRef(ref)
	if !ok || name != a.name {
		return 0, 0, errors.New("invalid Discord conversation reference")
	}
	channel, err := parseID(channelID)
	if err != nil {
		return 0, 0, err
	}
	var thread snowflake.ID
	if threadID != "" {
		thread, err = parseID(threadID)
	}
	return channel, thread, err
}

type apiFailure struct {
	error
	toolMessage string
}

func discordError(operation string, err error) error {
	if response, ok := errors.AsType[*rest.Error](err); ok && response.Response != nil {
		summary := fmt.Errorf("%s: Discord HTTP %d", operation, response.Response.StatusCode)
		message := strings.Join(strings.Fields(response.Message), " ")
		if message == "" {
			return summary
		}
		if response.Code == rest.JSONErrorCodeInvalidFormBody {
			var fields bytes.Buffer
			if json.Compact(&fields, response.Errors) == nil {
				message += " " + fields.String()
			}
		}
		return &apiFailure{summary, fmt.Sprintf("%d %s", response.Code, message)}
	}
	if cause := neterr.Cause(err); cause != nil {
		return fmt.Errorf("%s: %w", operation, cause)
	}
	return errors.New(operation)
}

func toolError(err error) error {
	if failure, ok := errors.AsType[*apiFailure](err); ok {
		return fmt.Errorf("%w: %.200s", err, failure.toolMessage)
	}
	return err
}

func (a *adapter) SetConversationFilter(accept func(domain.ConversationRef) bool) {
	a.acceptConversation = accept
}

func (a *adapter) DirectMessage(ctx context.Context, user string) (domain.ConversationRef, error) {
	id, err := parseID(user)
	if err != nil {
		return "", err
	}
	channel, err := a.api.CreateDMChannel(id, rest.WithCtx(ctx))
	if err != nil {
		return "", discordError("open Discord DM failed", err)
	}
	return domain.NewConversationRef(a.name, channel.ID().String(), ""), nil
}

func sender(user sdk.User, name string) domain.Sender {
	kind := domain.SenderHuman
	if user.Bot {
		kind = domain.SenderBot
	}
	return domain.Sender{ID: user.ID.String(), DisplayName: name, Kind: kind}
}
