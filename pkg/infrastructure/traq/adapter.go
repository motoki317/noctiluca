package traq

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	sdk "github.com/traPtitech/go-traq"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/util/lifecycle"
	"github.com/motoki317/noctiluca/prompts"
)

type Config struct {
	Origin      string
	AccessToken string
	Owner       string
}

var (
	_ domain.SourceInfoProvider    = (*adapter)(nil)
	_ domain.UserGroupProvider     = (*adapter)(nil)
	_ domain.DirectMessageProvider = (*adapter)(nil)
	_ domain.ConversationFilter    = (*adapter)(nil)
)

type adapter struct {
	name               string
	config             Config
	api                *sdk.APIClient
	files              *sdk.APIClient
	history            domain.EventRepository
	life               lifecycle.Group
	self               string
	started            time.Time
	users              sync.Map
	channels           sync.Map
	direct             sync.Map
	posted             sync.Map
	stamps             sync.Map
	acceptConversation func(domain.ConversationRef) bool
}

func newAdapter(name string, config Config, history domain.EventRepository) *adapter {
	config.Origin = strings.TrimRight(config.Origin, "/")
	client := http.Client{Timeout: 30 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	settings := sdk.NewConfiguration()
	settings.Servers = sdk.ServerConfigurations{{URL: config.Origin + "/api/v3"}}
	settings.DefaultHeader["Authorization"] = "Bearer " + config.AccessToken
	settings.HTTPClient = &client
	transport := http.DefaultTransport.(*http.Transport).Clone()
	// On a slow link, the kernel can still be sending upload bytes when this timeout starts.
	transport.ResponseHeaderTimeout = 2 * time.Minute
	fileClient := client
	fileClient.Timeout, fileClient.Transport = 0, transport
	fileSettings := *settings
	fileSettings.HTTPClient = &fileClient
	return &adapter{name: name, config: config, api: sdk.NewAPIClient(settings), files: sdk.NewAPIClient(&fileSettings), history: history}
}

var idPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

func validID(id string) bool { return idPattern.MatchString(id) }

func (a *adapter) destination(ref domain.ConversationRef) (string, string, error) {
	name, channel, message, ok := domain.ParseConversationRef(ref)
	if !ok || name != a.name || !validID(channel) || (message != "" && !validID(message)) {
		return "", "", errors.New("invalid traQ conversation reference")
	}
	return channel, message, nil
}

func (a *adapter) fileURL(id string) string { return a.config.Origin + "/files/" + id }

func (a *adapter) messageText(ref domain.ConversationRef, message domain.OutboundMessage) (string, string, error) {
	channel, quote, err := a.destination(ref)
	if err != nil {
		return "", "", err
	}
	text := message.Text
	for _, f := range message.Attachments {
		if !validID(f.Ref) {
			return "", "", errors.New("file_id must be a bare traQ file ID")
		}
		text += "\n" + a.fileURL(f.Ref)
	}
	if quote != "" {
		text += "\n" + a.config.Origin + "/messages/" + quote
	}
	return channel, text, validateText(text)
}

func validateText(text string) error {
	if !utf8.ValidString(text) || utf8.RuneCountInString(text) > 10000 {
		return errors.New(prompts.Render("traq-message", nil))
	}
	if strings.TrimSpace(text) == "" {
		return errors.New("traQ message must not be empty")
	}
	return nil
}

func (a *adapter) Send(ctx context.Context, ref domain.ConversationRef, message domain.OutboundMessage) (string, error) {
	result, err := a.post(ctx, ref, message)
	if err != nil {
		return "", err
	}
	return result.Id, nil
}

func embeddedPost(text string) sdk.PostMessageRequest {
	return sdk.PostMessageRequest{Content: text, Embed: new(true)}
}

func (a *adapter) post(ctx context.Context, ref domain.ConversationRef, message domain.OutboundMessage) (*sdk.Message, error) {
	channel, text, err := a.messageText(ref, message)
	if err != nil {
		return nil, err
	}
	result, response, err := a.api.MessageAPI.PostMessage(ctx, channel).PostMessageRequest(embeddedPost(text)).Execute()
	if err != nil {
		return nil, apiError("post traQ message", response, err)
	}
	if !validID(result.Id) {
		return nil, errors.New("traQ returned an invalid message ID")
	}
	a.posted.Store(result.Id, channel)
	return result, nil
}

func (a *adapter) Shutdown(ctx context.Context) error { return a.life.Shutdown(ctx) }

func (a *adapter) DirectMessage(ctx context.Context, user string) (domain.ConversationRef, error) {
	if !validID(user) {
		return "", errors.New("user must be a bare traQ user ID")
	}
	result, response, err := a.api.UserAPI.GetUserDMChannel(ctx, user).Execute()
	if err != nil {
		return "", apiError("resolve traQ direct message", response, err)
	}
	if !validID(result.Id) {
		return "", errors.New("traQ returned an invalid direct message channel ID")
	}
	a.direct.Store(result.Id, user)
	return domain.NewConversationRef(a.name, result.Id, ""), nil
}

func (a *adapter) SetConversationFilter(accept func(domain.ConversationRef) bool) {
	a.acceptConversation = accept
}

func (a *adapter) UserGroups(ctx context.Context, ids []string) (map[string][]string, error) {
	groups := make(map[string][]string, len(ids))
	for _, id := range ids {
		if !validID(id) {
			return nil, errors.New("group must be a bare traQ group ID")
		}
		members, response, err := a.api.GroupAPI.GetUserGroupMembers(ctx, id).Execute()
		if err != nil {
			return nil, apiError("read traQ group", response, err)
		}
		groups[id] = make([]string, 0, len(members))
		for _, member := range members {
			groups[id] = append(groups[id], member.Id)
		}
	}
	return groups, nil
}
