package slack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	sdk "github.com/slack-go/slack"

	"github.com/motoki317/noctiluca/pkg/domain"
)

type toolInput struct {
	Channel         string `json:"channel"`
	Thread          string `json:"thread_ts"`
	Timestamp       string `json:"timestamp"`
	Text            string `json:"text"`
	Status          string `json:"status"`
	ConfirmMentions bool   `json:"confirm_mentions"`
	Broadcast       bool   `json:"broadcast"`
	Query           string `json:"query"`
	Cursor          string `json:"cursor"`
	Oldest          string `json:"oldest"`
	Latest          string `json:"latest"`
	Limit           int    `json:"limit"`
	Page            int    `json:"page"`
	FileID          string `json:"file_id"`
	Path            string `json:"path"`
	Title           string `json:"title"`
	Remove          bool   `json:"remove"`
	Emoji           string `json:"emoji"`
	Choices         labels `json:"choices"`
}

func (a *adapter) statusGuidance() string {
	return fmt.Sprintf(`Use the same thread_ts as %s_send for a thread status. For a top-level reply, omit thread_ts and pass the input timestamp for a temporary :eyes: reaction. Either ends when you post there, set status="", or one hour passes.`, a.name)
}

func (a *adapter) ToolNotes(ctx context.Context) string {
	notes := fmt.Sprintf(`Use bare Slack channel IDs. The input's channel, thread_ts, and timestamp identify the channel, thread, and message.
For a top-level input, omit thread_ts for chat and quick answers. For work, set thread_ts to timestamp to start a thread.
For an existing thread, copy thread_ts. In a DM, reply in the conversation where the input arrived.
Write %[1]s_send and %[1]s_edit text, including file captions, in Markdown, not in the Slack mrkdwn that inputs and read tools show:
- Bold takes two asterisks, because one makes italics.
- Start each list item with "- " or "1. ", because "•" stays plain text.
- Write each URL as <url>, <url|label>, or [label](url). A bare URL that touches other text links wrongly or not at all, and a hostname without a scheme stays plain text.
- Leave &, <, and > unescaped, unlike in mrkdwn.
- Put a code block's opening `+"```"+` on its own line or after only a language tag. Slack takes any text after it as the tag and drops that text.
- Mention people as @handle or copy <@U…|name> from an input. Never type a user ID from memory. The result lists who each mention resolved to.
- A pipe table shows as a table.
If you need tools besides %[1]s_send and %[1]s_edit, call %[1]s_set_status once when you decide to answer, before using those tools. %[2]s
Set it again if work continues after a progress post. Clear it with status="" if you decide not to answer. Subagents can change thread status text with %[1]s_update_status. Use %[1]s_react for lasting reactions.
In a channel, you take part in a thread once you post in it or add a reaction to its parent message. You then receive the replies posted after that. To follow a thread without posting in it, react to its parent.
Any reaction on the parent counts, including one that marks the message as started or done. A reaction on a reply does not. If you remove all your reactions from the parent and never posted in the thread, its replies stop reaching you.`, a.name, a.statusGuidance())
	if a.owner == "" {
		return notes
	}
	a.ownerDMMu.Lock()
	defer a.ownerDMMu.Unlock()
	if a.ownerDM == "" {
		ref, err := a.DirectMessage(ctx, a.owner)
		if err != nil {
			slog.WarnContext(ctx, "Resolve owner DM for tool notes failed", "messaging", a.name, "error", err)
			return notes
		}
		channel, _, err := a.destination(ref)
		if err != nil {
			slog.WarnContext(ctx, "Invalid owner DM for tool notes", "messaging", a.name, "error", err)
			return notes
		}
		a.ownerDM = channel
	}
	return notes + fmt.Sprintf("\nOwner DM: use %s_send with channel=%s and no thread_ts.", a.name, a.ownerDM)
}

func (a *adapter) Tools() []domain.Tool {
	str := map[string]any{"type": "string", "minLength": 1}
	oldest := maps.Clone(str)
	oldest["description"] = "Read only messages after this message ts."
	latest := maps.Clone(str)
	latest["description"] = "Read only messages before this message ts."
	limit := map[string]any{"type": "integer", "minimum": 1, "maximum": 100}
	tool := func(name, description string, properties map[string]any, required []string, handler func(context.Context, toolInput) (any, error)) domain.Tool {
		schema, _ := json.Marshal(map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false})
		return domain.Tool{MainSessionOnly: name == "send" || name == "edit" || name == "react" || name == "set_status", Name: a.name + "_" + name, ReadOnly: name == "read" || name == "search", Description: description, InputSchema: schema, Handler: func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
			var input toolInput
			if err := json.Unmarshal(raw, &input); err != nil {
				return nil, err
			}
			if input.Channel != "" && strings.ContainsAny(input.Channel, ": \t\n\r") {
				return nil, errors.New("channel must be a bare Slack channel ID")
			}
			if input.Limit == 0 {
				input.Limit = 20
			}
			if input.Page == 0 {
				input.Page = 1
			}
			result, err := handler(ctx, input)
			if err != nil {
				return nil, err
			}
			return json.Marshal(result)
		}}
	}
	// setStatus also sends the text as a loading message, and Slack rejects one over 50 characters.
	status := map[string]any{"type": "string", "maxLength": 50}
	title := maps.Clone(str)
	title["maxLength"] = 200
	title["description"] = "Short summary shown as the thread's title."
	choices := map[string]any{"type": "array", "minItems": 1, "maxItems": maxChoices, "items": map[string]any{"type": "string", "minLength": 1, "maxLength": maxLabel}}
	progress := maps.Clone(status)
	progress["minLength"] = 1
	return []domain.Tool{
		tool("read", "With thread_ts, read that thread; otherwise read recent channel messages. Returns messages and the next cursor.", map[string]any{
			"channel": str, "thread_ts": str, "limit": limit, "cursor": str, "oldest": oldest, "latest": latest,
		}, []string{"channel"}, func(ctx context.Context, in toolInput) (any, error) {
			if in.Thread != "" {
				return a.readThread(ctx, in)
			}
			return a.readHistory(ctx, in)
		}),
		tool("search", "Search Slack messages.", map[string]any{"query": str, "limit": limit, "page": map[string]any{"type": "integer", "minimum": 1}}, []string{"query"}, a.search),
		tool("download_file", "Download a file to a new local path as raw bytes.", map[string]any{"file_id": str, "path": str}, []string{"file_id", "path"}, a.download),
		tool("react", "Add an emoji reaction, or set remove to delete your own. React to a channel's top-level message to receive its thread replies.", map[string]any{"channel": str, "timestamp": str, "emoji": str, "remove": map[string]any{"type": "boolean"}}, []string{"channel", "timestamp", "emoji"}, func(ctx context.Context, in toolInput) (any, error) {
			if err := a.changeReaction(ctx, in); err != nil {
				if in.Remove {
					return nil, slackError("remove Slack reaction failed", err)
				}
				return nil, slackError("add Slack reaction failed", err)
			}
			return map[string]bool{"ok": true}, nil
		}),
		tool("set_status", a.statusGuidance(), map[string]any{"channel": str, "thread_ts": str, "timestamp": str, "status": status, "title": title}, []string{"channel", "status"}, a.setStatus),
		tool("update_status", "Change the progress text of a thread status the main session already set. Subagents can use this tool. It cannot start, extend, or clear a status.", map[string]any{"channel": str, "thread_ts": str, "status": progress}, []string{"channel", "thread_ts", "status"}, a.updateStatus),
		tool("send", domain.PostingGuidance+" Set choices on a text post to show buttons. A click arrives as a new input. Omit thread_ts for a top-level post. To mention someone outside the thread other than the owner or this bot, set confirm_mentions to true. Set broadcast to show a thread reply in the channel too. Supply path to upload a file with text as its caption. Broadcasting a file requires a PNG, JPEG, or GIF image; read tools show no files on a broadcast image.", map[string]any{"choices": choices, "path": str, "title": str, "channel": str, "thread_ts": str, "text": str, "broadcast": map[string]any{"type": "boolean"}, "confirm_mentions": map[string]any{"type": "boolean"}}, []string{"channel"}, a.sendTool),
		tool("edit", `Replace the text of a message that you posted. To correct or update your post, rewrite it in place as clean final text, with no "edit:" marks or notes on what changed. Instead of text, set broadcast to also show your thread reply in the channel.`, map[string]any{"channel": str, "timestamp": str, "text": str, "broadcast": map[string]any{"type": "boolean"}}, []string{"channel", "timestamp"}, a.edit),
	}
}

type messageView struct {
	User        string              `json:"user,omitempty"`
	Text        string              `json:"text"`
	Timestamp   string              `json:"ts"`
	Thread      string              `json:"thread_ts,omitempty"`
	Files       []domain.Attachment `json:"files,omitempty"`
	Reactions   []reactionView      `json:"reactions,omitempty"`
	Attachments []attachmentView    `json:"attachments,omitempty"`
}

type attachmentView struct {
	Title    string `json:"title,omitempty"`
	Text     string `json:"text,omitempty"`
	Fallback string `json:"fallback,omitempty"`
}

func (a *adapter) attachmentsView(ctx context.Context, attachments []sdk.Attachment) []attachmentView {
	var result []attachmentView
	for _, att := range attachments {
		if text := blockText(att.Blocks); text != "" {
			result = append(result, attachmentView{Text: a.RenderText(ctx, text)})
		} else if att.Title != "" || att.Text != "" || att.Fallback != "" {
			result = append(result, attachmentView{Title: a.RenderText(ctx, att.Title), Text: a.RenderText(ctx, att.Text), Fallback: a.RenderText(ctx, att.Fallback)})
		}
	}
	return result
}

type reactionView struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

func (a *adapter) messagesView(ctx context.Context, messages []sdk.Message) []messageView {
	result := make([]messageView, 0, len(messages))
	for _, m := range messages {
		v := messageView{User: a.mention(ctx, m.User), Text: a.RenderText(ctx, messageBodyText(m.Text, m.Blocks)), Timestamp: m.Timestamp, Thread: m.ThreadTimestamp}
		v.Attachments = a.attachmentsView(ctx, m.Attachments)
		for _, f := range m.Files {
			v.Files = append(v.Files, domain.Attachment{Ref: f.ID, Name: f.Name, MIMEType: f.Mimetype})
		}
		for _, r := range m.Reactions {
			v.Reactions = append(v.Reactions, reactionView{Name: r.Name, Count: r.Count})
		}
		result = append(result, v)
	}
	return result
}

func slackError(operation string, err error) error {
	var response sdk.SlackErrorResponse
	if errors.As(err, &response) {
		return fmt.Errorf("%s: %s", operation, response.Err)
	}
	return errors.New(operation)
}

func (a *adapter) needsUserToken(err error) bool {
	var response sdk.SlackErrorResponse
	return a.reader != a.bot && errors.As(err, &response) && (response.Err == "not_in_channel" || response.Err == "channel_not_found")
}

func (a *adapter) replies(ctx context.Context, params *sdk.GetConversationRepliesParameters) ([]sdk.Message, bool, string, error) {
	messages, more, cursor, err := a.bot.GetConversationRepliesContext(ctx, params)
	if a.needsUserToken(err) {
		return a.reader.GetConversationRepliesContext(ctx, params)
	}
	return messages, more, cursor, err
}

func (a *adapter) resultContext(ctx context.Context, in toolInput, page []sdk.Message) map[string]any {
	result := map[string]any{"channel": a.channelName(ctx, in.Channel, "")}
	if in.Thread != "" {
		root := a.rootText(ctx, in.Channel, in.Thread, page)
		line, _, _ := strings.Cut(root, "\n")
		chars := []rune(a.RenderText(ctx, strings.TrimSpace(line)))
		if len(chars) > 80 {
			chars = append(chars[:80], '…')
		}
		if len(chars) > 0 {
			result["thread"] = string(chars)
		}
	}
	return result
}

func (a *adapter) readThread(ctx context.Context, in toolInput) (any, error) {
	params := &sdk.GetConversationRepliesParameters{
		ChannelID: in.Channel,
		Timestamp: in.Thread,
		Limit:     in.Limit,
		Cursor:    in.Cursor,
		Oldest:    in.Oldest,
		Latest:    in.Latest,
	}
	messages, more, cursor, err := a.replies(ctx, params)
	if err != nil {
		return nil, slackError("read Slack thread failed", err)
	}
	result := a.resultContext(ctx, in, messages)
	// Slack can return the thread parent outside the requested time range.
	if in.Oldest != "" || in.Latest != "" {
		oldest, latest := timestamp(in.Oldest), timestamp(in.Latest)
		messages = slices.DeleteFunc(messages, func(message sdk.Message) bool {
			at := timestamp(message.Timestamp)
			return (in.Oldest != "" && !at.After(oldest)) || (in.Latest != "" && !at.Before(latest))
		})
	}
	result["messages"] = a.messagesView(ctx, messages)
	result["has_more"] = more
	result["next_cursor"] = cursor
	return result, nil
}

func (a *adapter) readHistory(ctx context.Context, in toolInput) (any, error) {
	params := &sdk.GetConversationHistoryParameters{
		ChannelID: in.Channel,
		Limit:     in.Limit,
		Cursor:    in.Cursor,
		Oldest:    in.Oldest,
		Latest:    in.Latest,
	}
	result, err := a.bot.GetConversationHistoryContext(ctx, params)
	if a.needsUserToken(err) {
		result, err = a.reader.GetConversationHistoryContext(ctx, params)
	}
	if err != nil {
		return nil, slackError("read Slack history failed", err)
	}
	response := a.resultContext(ctx, in, nil)
	response["messages"] = a.messagesView(ctx, result.Messages)
	response["has_more"] = result.HasMore
	response["next_cursor"] = result.ResponseMetaData.NextCursor
	return response, nil
}

func (a *adapter) search(ctx context.Context, in toolInput) (any, error) {
	result, err := a.reader.SearchMessagesContext(ctx, in.Query, sdk.SearchParameters{Count: in.Limit, Page: in.Page, Sort: "timestamp", SortDirection: "desc"})
	if err != nil {
		return nil, slackError("search Slack messages failed", err)
	}
	matches := make([]map[string]any, 0, len(result.Matches))
	for _, m := range result.Matches {
		match := map[string]any{
			"channel":   m.Channel.ID,
			"private":   m.Channel.IsPrivate || m.Channel.IsMPIM || strings.HasPrefix(m.Channel.ID, "D"),
			"user":      a.mention(ctx, m.User),
			"text":      a.RenderText(ctx, messageBodyText(m.Text, m.Blocks)),
			"ts":        m.Timestamp,
			"permalink": m.Permalink,
		}
		if attachments := a.attachmentsView(ctx, m.Attachments); len(attachments) > 0 {
			match["attachments"] = attachments
		}
		matches = append(matches, match)
	}
	return map[string]any{"matches": matches, "total": result.Total, "page": in.Page}, nil
}

func (a *adapter) download(ctx context.Context, in toolInput) (any, error) {
	file, _, _, err := a.reader.GetFileInfoContext(ctx, in.FileID, 0, 0)
	if err != nil {
		return nil, slackError("read Slack file failed", err)
	}
	if file.URLPrivateDownload == "" {
		return nil, errors.New("file has no Slack private download URL")
	}
	if err := os.MkdirAll(filepath.Dir(in.Path), 0o700); err != nil {
		return nil, err
	}
	out, err := os.OpenFile(in.Path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	defer out.Close()
	if err := a.reader.GetFileContext(ctx, file.URLPrivateDownload, out); err != nil {
		_ = out.Close()
		_ = os.Remove(in.Path)
		return nil, slackError("download Slack file failed", err)
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(in.Path)
		return nil, err
	}
	return map[string]string{"path": in.Path, "id": file.ID}, nil
}

func (a *adapter) upload(ctx context.Context, in toolInput) (map[string]any, error) {
	if in.Broadcast && in.Thread == "" {
		return nil, errors.New("broadcast requires thread_ts")
	}
	file, err := os.Open(in.Path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !stat.Mode().IsRegular() || stat.Size() == 0 {
		return nil, errors.New("upload requires a nonempty regular file")
	}
	filename := filepath.Base(in.Path)
	params := sdk.UploadFileParameters{Reader: file, FileSize: int(stat.Size()), Filename: filename, Title: in.Title, Channel: in.Channel, ThreadTimestamp: in.Thread}
	if in.Broadcast {
		var header [512]byte
		n, err := file.ReadAt(header[:], 0)
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		switch http.DetectContentType(header[:n]) {
		case "image/png", "image/jpeg", "image/gif":
		default:
			return nil, errors.New("broadcast requires a PNG, JPEG, or GIF image")
		}
		params.Channel, params.ThreadTimestamp = "", ""
	} else if in.Text != "" {
		params.Blocks.BlockSet = []sdk.Block{sdk.NewMarkdownBlock("", in.Text)}
	}
	fileID, id, err := a.postFile(ctx, in, params)
	if err != nil {
		return nil, err
	}
	message := domain.OutboundMessage{Text: in.Text, Attachments: []domain.Attachment{{Ref: fileID, Name: filename}}}
	if err := a.record(ctx, id, Conversation(a.name, in.Channel, in.Thread), message); err != nil {
		return nil, err
	}
	// The user token may lack access to files the bot uploads.
	info, _, _, err := a.bot.GetFileInfoContext(ctx, fileID, 0, 0)
	var sdkErr sdk.SlackErrorResponse
	if a.reader != a.bot && errors.As(err, &sdkErr) && sdkErr.Err == "missing_scope" {
		info, _, _, err = a.reader.GetFileInfoContext(ctx, fileID, 0, 0)
	}
	response := a.resultContext(ctx, in, nil)
	response["id"] = fileID
	if err != nil {
		response["warning"] = "The file was posted, but the permalink is unavailable. Do not send the file again."
	} else {
		response["permalink"] = info.Permalink
	}
	return response, nil
}

func (a *adapter) postFile(ctx context.Context, in toolInput, params sdk.UploadFileParameters) (string, string, error) {
	statuses := a.lockStatuses(in.Channel)
	defer statuses.Unlock()
	result, err := a.bot.UploadFileContext(ctx, params)
	if err != nil {
		return "", "", slackError("upload Slack file failed", err)
	}
	id := result.ID
	if in.Broadcast {
		id, err = a.broadcastImage(ctx, in, result.ID, params.Filename)
		if err != nil {
			return "", "", err
		}
	}
	a.posted(statuses, in.Thread)
	return result.ID, id, nil
}

func (a *adapter) broadcastImage(ctx context.Context, in toolInput, fileID, filename string) (string, error) {
	var blocks []sdk.Block
	if in.Text != "" {
		blocks = append(blocks, sdk.NewMarkdownBlock("", in.Text))
	}
	blocks = append(blocks, sdk.NewImageBlockSlackFile(&sdk.SlackFileObject{ID: fileID}, filename, "", nil))
	options := postOptions(in.Thread, true, sdk.MsgOptionBlocks(blocks...))
	for attempt := 0; ; attempt++ {
		_, timestamp, err := a.bot.PostMessageContext(ctx, in.Channel, options...)
		if err == nil {
			return timestamp, nil
		}
		var response sdk.SlackErrorResponse
		if attempt == 5 || !errors.As(err, &response) || response.Err != "invalid_blocks" {
			return "", slackError("broadcast Slack image failed", err)
		}
		timer := time.NewTimer(2 * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return "", ctx.Err()
		case <-timer.C:
		}
	}
}

func (a *adapter) changeReaction(ctx context.Context, in toolInput) error {
	item := sdk.ItemRef{Channel: in.Channel, Timestamp: in.Timestamp}
	emoji := strings.Trim(in.Emoji, ":")
	if !in.Remove {
		return a.bot.AddReactionContext(ctx, emoji, item)
	}
	err := a.bot.RemoveReactionContext(ctx, emoji, item)
	// Invalidate even on error: Slack may have applied the removal before the error response.
	a.joinedThreads.Delete(Conversation(a.name, in.Channel, in.Timestamp))
	return err
}

const maxMarkdown = 12000

func (a *adapter) resolveMarkdown(ctx context.Context, text string) (string, mentions, error) {
	text, ms, err := a.resolveText(ctx, text)
	if err != nil {
		return "", nil, err
	}
	if utf8.RuneCountInString(text) > maxMarkdown {
		return "", nil, fmt.Errorf("text must be at most %d characters; split it into several posts", maxMarkdown)
	}
	return text, ms, nil
}

func (a *adapter) sendTool(ctx context.Context, in toolInput) (any, error) {
	if in.Path != "" && in.Choices != nil {
		return nil, errors.New("choices cannot be used with path")
	}
	if in.Path == "" {
		if in.Title != "" {
			return nil, errors.New("title requires path")
		}
		if in.Text == "" {
			return nil, errors.New("send requires text or path")
		}
	}
	text, ms, err := a.resolveMarkdown(ctx, in.Text)
	if err != nil {
		return nil, err
	}
	in.Text = text
	if err := a.verifyParticipants(ctx, in, ms); err != nil {
		return nil, err
	}
	if in.Path != "" {
		r, err := a.upload(ctx, in)
		if err != nil {
			return nil, err
		}
		return ms.report(r), nil
	}
	ref := Conversation(a.name, in.Channel, in.Thread)
	message := domain.OutboundMessage{Text: in.Text}
	content := sdk.MsgOptionMarkdownText(in.Text)
	if in.Choices != nil {
		block, err := choiceBlock(in.Choices)
		if err != nil {
			return nil, err
		}
		content = choiceContent(in.Text, block)
	}
	id, err := a.post(ctx, ref, content, in.Broadcast)
	if err != nil {
		return nil, err
	}
	if err := a.record(ctx, id, ref, message); err != nil {
		return nil, err
	}
	result := a.resultContext(ctx, in, nil)
	result["id"] = id
	return ms.report(result), nil
}

func (a *adapter) edit(ctx context.Context, in toolInput) (any, error) {
	if (in.Text != "") == in.Broadcast {
		return nil, errors.New("set exactly one of text or broadcast: true")
	}
	text, ms, err := a.resolveMarkdown(ctx, in.Text)
	if err != nil {
		return nil, err
	}
	option := sdk.MsgOptionMarkdownText(text)
	if in.Broadcast {
		option = sdk.MsgOptionBroadcast()
	} else {
		lock := a.lockStatuses(in.Channel)
		defer lock.Unlock()
		m, err := a.currentMessage(ctx, in.Channel, in.Timestamp)
		if err != nil {
			return nil, err
		}
		for _, b := range m.Blocks.BlockSet {
			if b.ID() == choicesID || b.ID() == chosenID {
				option = choiceContent(text, b)
				break
			}
		}
	}
	if _, _, _, err := a.bot.UpdateMessageContext(ctx, in.Channel, in.Timestamp, option); err != nil {
		return nil, slackError("edit Slack message failed", err)
	}
	return ms.report(map[string]any{"ok": true}), nil
}

func (a *adapter) record(ctx context.Context, id string, ref domain.ConversationRef, message domain.OutboundMessage) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := a.history.SaveOutbound(ctx, domain.SentMessage{ID: id, Conversation: ref, Message: message, SentAt: time.Now()}); err != nil {
		return errors.New("posted to Slack but history recording failed")
	}
	return nil
}
