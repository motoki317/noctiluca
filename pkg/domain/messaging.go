package domain

import (
	"context"
	"regexp"
	"time"
)

var messagingNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

func ValidMessagingName(name string) bool { return messagingNamePattern.MatchString(name) }

type SourceInfo struct {
	Location     string
	Conversation string
	Sender       string
	ThreadAt     time.Time
	ThreadText   string
}

type SourceInfoProvider interface {
	SourceInfo(ctx context.Context, event InboundEvent, fetchRoot bool) SourceInfo
}

type TextRenderer interface {
	RenderText(ctx context.Context, text string) string
}

type OutboundMessage struct {
	Text        string
	Attachments []Attachment
}

type MessagingAdapter interface {
	Shutdown(context.Context) error
	Start(ctx context.Context, consume func(context.Context, InboundEvent) error) error
	Send(ctx context.Context, conversation ConversationRef, message OutboundMessage) (string, error)
	Tools() []Tool
	ToolNotes(context.Context) string
}

type UserGroupProvider interface {
	UserGroups(ctx context.Context, ids []string) (map[string][]string, error)
}

type DirectMessageProvider interface {
	DirectMessage(ctx context.Context, userID string) (ConversationRef, error)
}

type ConversationFilter interface {
	SetConversationFilter(accepts func(ConversationRef) bool)
}

const PostingGuidance = "Post only when someone addresses you (a mention, a request to you, or a DM), or to report requested work. " +
	"If the message arrived before your last reply, answer only what it adds. Do not repeat your previous reply. " +
	"If a follow-up asks to append a phrase, send only that phrase once the answer is posted."
