package slack

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	sdk "github.com/slack-go/slack"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/prompts"
)

const (
	choicesID       = "noctiluca_choices"
	chosenID        = "noctiluca_chosen"
	maxChoices      = 5
	maxLabel        = 75
	choiceRefPrefix = "choice-"
)

type labels []string

func (c *labels) UnmarshalJSON(data []byte) error {
	var labels []string
	if err := json.Unmarshal(data, &labels); err != nil || labels == nil {
		return errors.New("choices must be a list of strings")
	}
	*c = labels
	return nil
}

func choiceContent(text string, footer sdk.Block) sdk.MsgOption {
	return sdk.MsgOptionBlocks(sdk.NewMarkdownBlock("", text), footer)
}

func choiceBlock(labels []string) (*sdk.ActionBlock, error) {
	if len(labels) == 0 || len(labels) > maxChoices {
		return nil, fmt.Errorf("provide 1 to %d labels for choices", maxChoices)
	}
	var buttons []sdk.BlockElement
	for i, label := range labels {
		if strings.TrimSpace(label) == "" || utf8.RuneCountInString(label) > maxLabel {
			return nil, fmt.Errorf("choice %d must be nonblank and at most %d characters", i+1, maxLabel)
		}
		buttons = append(buttons, sdk.NewButtonBlockElement(strconv.Itoa(i), label, sdk.NewTextBlockObject("plain_text", label, false, false)))
	}
	return sdk.NewActionBlock(choicesID, buttons...), nil
}

// reactions.get returns the current message even for replies whose thread_ts the editor does not know.
func (a *adapter) currentMessage(ctx context.Context, channel, ts string) (*sdk.Message, error) {
	item, err := a.bot.GetReactionsContext(ctx, sdk.ItemRef{Channel: channel, Timestamp: ts}, sdk.GetReactionsParameters{})
	if err != nil {
		return nil, slackError("read Slack message failed", err)
	}
	if item.Message == nil || item.Message.Timestamp != ts {
		return nil, errors.New("could not find the requested Slack message")
	}
	return item.Message, nil
}

func (a *adapter) lockChoices(channel string) *sync.Mutex {
	value, _ := a.choiceLocks.LoadOrStore(channel, &sync.Mutex{})
	lock := value.(*sync.Mutex)
	lock.Lock()
	return lock
}

func (a *adapter) choose(ctx context.Context, callback sdk.InteractionCallback, consume func(context.Context, domain.InboundEvent) error) error {
	actions := callback.ActionCallback.BlockActions
	channel, ts, user := callback.Channel.ID, callback.Message.Timestamp, callback.User.ID
	if callback.Type != sdk.InteractionTypeBlockActions || len(actions) != 1 || channel == "" || ts == "" || user == "" || user == a.selfUser || callback.User.IsBot {
		return nil
	}
	action := actions[0]
	if action == nil || action.Type != "button" || action.BlockID != choicesID {
		return nil
	}
	// Serialize with text edits so neither write restores the other's stale blocks.
	lock := a.lockChoices(channel)
	defer lock.Unlock()
	m, err := a.currentMessage(ctx, channel, ts)
	if err != nil {
		slog.WarnContext(ctx, "Could not check Slack choices", "error", err)
		return nil
	}
	if !a.isSelf(m.User, m.BotID) {
		return nil
	}
	blocks := m.Blocks.BlockSet
	i := matchingChoice(blocks, action)
	if i < 0 {
		return nil
	}
	var accepted bool
	event := domain.InboundEvent{
		SourceKey: a.name + ":choice:" + channel + ":" + ts, Accepted: &accepted, Kind: domain.InboundEventMessage,
		Conversation: Conversation(a.name, channel, cmp.Or(m.ThreadTimestamp, ts)), Parent: Conversation(a.name, channel, ""),
		MessageRef: Conversation(a.name, channel, choiceRefPrefix+ts), Direct: strings.HasPrefix(channel, "D"),
		Sender: domain.Sender{ID: user, Kind: domain.SenderHuman}, ReceivedAt: time.Now(),
		Text: prompts.Render("slack-click", prompts.Click{User: user, Choice: action.Value, Message: ts}),
	}
	if err := consume(ctx, event); err != nil {
		return err
	}
	if !accepted {
		return nil
	}
	blocks[i] = sdk.NewContextBlock(chosenID, sdk.NewTextBlockObject("mrkdwn", "<@"+user+"> chose", false, true), sdk.NewTextBlockObject("plain_text", action.Value, false, false))
	if _, _, _, err := a.bot.UpdateMessageContext(ctx, channel, ts, sdk.MsgOptionBlocks(blocks...)); err != nil {
		slog.WarnContext(ctx, "Could not mark Slack choice", "error", slackError("update message failed", err))
	}
	return nil
}

func matchingChoice(blocks []sdk.Block, action *sdk.BlockAction) int {
	for i, block := range blocks {
		b, ok := block.(*sdk.ActionBlock)
		if !ok || b.BlockID != choicesID || b.Elements == nil {
			continue
		}
		for _, element := range b.Elements.ElementSet {
			button, ok := element.(*sdk.ButtonBlockElement)
			if ok && button.ActionID == action.ActionID && button.Value != "" && button.Value == action.Value {
				return i
			}
		}
	}
	return -1
}
