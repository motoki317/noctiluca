package slack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	sdk "github.com/slack-go/slack"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/prompts"
)

type toolInput struct {
	Channel         string   `json:"channel"`
	Thread          string   `json:"thread_ts"`
	Timestamp       string   `json:"timestamp"`
	Status          string   `json:"status"`
	Text            string   `json:"text"`
	ConfirmMentions bool     `json:"confirm_mentions"`
	Broadcast       bool     `json:"broadcast"`
	Query           string   `json:"query"`
	Cursor          string   `json:"cursor"`
	Oldest          string   `json:"oldest"`
	Latest          string   `json:"latest"`
	Limit           int      `json:"limit"`
	Page            int      `json:"page"`
	FileID          string   `json:"file_id"`
	Paths           []string `json:"paths"`
	Path            string   `json:"path"`
	Title           string   `json:"title"`
	Remove          bool     `json:"remove"`
	Emoji           string   `json:"emoji"`
	Choices         labels   `json:"choices"`
}

func (a *adapter) ToolNotes(ctx context.Context) string {
	return prompts.Render("slack", prompts.SlackNotes{Name: a.name, OwnerDM: a.ownerChannel(ctx)})
}

func (a *adapter) ownerChannel(ctx context.Context) string {
	if a.owner == "" {
		return ""
	}
	a.ownerDMMu.Lock()
	defer a.ownerDMMu.Unlock()
	if a.ownerDM == "" {
		ref, err := a.DirectMessage(ctx, a.owner)
		if err != nil {
			slog.WarnContext(ctx, "Resolve owner DM for tool notes failed", "messaging", a.name, "error", err)
			return ""
		}
		channel, _, err := a.destination(ref)
		if err != nil {
			slog.WarnContext(ctx, "Invalid owner DM for tool notes", "messaging", a.name, "error", err)
			return ""
		}
		a.ownerDM = channel
	}
	return a.ownerDM
}

func (a *adapter) Tools() []domain.Tool {
	tool := func(name string, handler func(context.Context, toolInput) (any, error)) domain.Tool {
		t := domain.Builtin("slack", name, nil)
		t.Name = a.name + "_" + t.Name
		t.Handler = func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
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
		}
		return t
	}
	return []domain.Tool{
		tool("read", func(ctx context.Context, in toolInput) (any, error) {
			if in.Thread != "" {
				return a.readThread(ctx, in)
			}
			return a.readHistory(ctx, in)
		}),
		tool("search", a.search),
		tool("download_file", a.download),
		tool("react", func(ctx context.Context, in toolInput) (any, error) {
			if err := a.changeReaction(ctx, in); err != nil {
				if in.Remove {
					return nil, slackError("remove Slack reaction failed", err)
				}
				return nil, slackError("add Slack reaction failed", err)
			}
			return map[string]bool{"ok": true}, nil
		}),
		tool("set_status", a.setStatus),
		tool("send", a.sendTool),
		tool("edit", a.edit),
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

// slackError passes on only causes that cannot carry a token or a secret URL. A *url.Error does carry its URL.
func slackError(operation string, err error) error {
	if response, ok := errors.AsType[sdk.SlackErrorResponse](err); ok {
		return fmt.Errorf("%s: %s", operation, response.Err)
	}
	if limited, ok := errors.AsType[*sdk.RateLimitedError](err); ok {
		return fmt.Errorf("%s: %w", operation, limited)
	}
	if status, ok := errors.AsType[sdk.StatusCodeError](err); ok {
		return fmt.Errorf("%s: %w", operation, status)
	}
	if connection, ok := errors.AsType[*net.OpError](err); ok {
		return fmt.Errorf("%s: %w", operation, connection)
	}
	for _, cause := range []error{context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, cause) {
			return fmt.Errorf("%s: %w", operation, cause)
		}
	}
	if network, ok := errors.AsType[net.Error](err); ok && network.Timeout() {
		return fmt.Errorf("%s: network timeout", operation)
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

func validateUpload(file *os.File, broadcast bool) (sdk.GetUploadURLExternalParameters, error) {
	var params sdk.GetUploadURLExternalParameters
	stat, err := file.Stat()
	if err != nil {
		return params, err
	}
	if !stat.Mode().IsRegular() || stat.Size() == 0 {
		return params, fmt.Errorf("%s: upload requires a nonempty regular file", file.Name())
	}
	if broadcast {
		var header [512]byte
		n, err := file.ReadAt(header[:], 0)
		if err != nil && !errors.Is(err, io.EOF) {
			return params, err
		}
		switch http.DetectContentType(header[:n]) {
		case "image/png", "image/jpeg", "image/gif":
		default:
			return params, fmt.Errorf("%s: broadcast requires a PNG, JPEG, or GIF image", file.Name())
		}
	}
	return sdk.GetUploadURLExternalParameters{FileName: stat.Name(), FileSize: int(stat.Size())}, nil
}

func (a *adapter) upload(ctx context.Context, in toolInput, choices *sdk.ActionBlock) (map[string]any, error) {
	if in.Broadcast && in.Thread == "" {
		return nil, errors.New("broadcast requires thread_ts")
	}
	type upload struct {
		file   *os.File
		params sdk.GetUploadURLExternalParameters
	}
	var uploads []upload
	for _, path := range in.Paths {
		file, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		params, err := validateUpload(file, in.Broadcast)
		if err != nil {
			return nil, err
		}
		uploads = append(uploads, upload{file, params})
	}
	var complete sdk.CompleteUploadExternalParameters
	message := domain.OutboundMessage{Text: in.Text}
	for _, u := range uploads {
		ticket, err := a.bot.GetUploadURLExternalContext(ctx, u.params)
		if err != nil {
			return nil, slackError("get Slack upload URL failed", err)
		}
		err = a.bot.UploadToURL(ctx, sdk.UploadToURLParameters{UploadURL: ticket.UploadURL, Reader: u.file, Filename: u.params.FileName})
		if err != nil {
			return nil, slackError("upload Slack file failed", err)
		}
		complete.Files = append(complete.Files, sdk.FileSummary{ID: ticket.FileID})
		message.Attachments = append(message.Attachments, domain.Attachment{Ref: ticket.FileID, Name: u.params.FileName})
	}
	var blocks []sdk.Block
	if in.Text != "" {
		blocks = append(blocks, sdk.NewMarkdownBlock("", in.Text))
	}
	if in.Broadcast {
		for _, file := range message.Attachments {
			blocks = append(blocks, sdk.NewImageBlockSlackFile(&sdk.SlackFileObject{ID: file.Ref}, file.Name, "", nil))
		}
	}
	if choices != nil {
		blocks = append(blocks, choices)
	}
	if !in.Broadcast {
		complete.Channel, complete.ThreadTimestamp = in.Channel, in.Thread
		complete.Blocks.BlockSet = blocks
	}
	result, err := a.bot.CompleteUploadExternalContext(ctx, complete)
	if err != nil {
		return nil, slackError("complete Slack upload failed", err)
	}
	if len(result.Files) != len(uploads) {
		return nil, fmt.Errorf("unexpected Slack upload count: got %d, want %d", len(result.Files), len(uploads))
	}
	var id string
	if in.Broadcast {
		id, err = a.broadcastImages(ctx, in, blocks)
		if err != nil {
			return nil, err
		}
	}
	var files []map[string]string
	wait, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for _, file := range complete.Files {
		info, infoErr := a.uploadInfo(wait, file.ID)
		if infoErr != nil {
			files = append(files, map[string]string{"id": file.ID, "warning": prompts.Render("slack-upload", nil)})
			if id == "" {
				err = slackError("read Slack file failed", infoErr)
			}
			continue
		}
		files = append(files, map[string]string{"id": file.ID, "permalink": info.Permalink})
		if id == "" {
			id, err = a.waitForShare(wait, in, info)
		}
	}
	if id == "" {
		if wait.Err() != nil {
			err = wait.Err()
		}
		id = complete.Files[0].ID
	}
	if recordErr := a.record(ctx, id, domain.NewConversationRef(a.name, in.Channel, in.Thread), message); recordErr != nil {
		return nil, recordErr
	}
	if err != nil {
		return nil, fmt.Errorf("upload accepted by Slack but post unconfirmed: %w", err)
	}
	response := a.resultContext(ctx, in, nil)
	response["files"] = files
	return response, nil
}

func (a *adapter) waitForShare(ctx context.Context, in toolInput, file *sdk.File) (string, error) {
	for {
		for _, shares := range [][]sdk.ShareFileInfo{file.Shares.Public[in.Channel], file.Shares.Private[in.Channel]} {
			for _, share := range shares {
				if share.Ts != "" && (share.ThreadTs == in.Thread || in.Thread == "" && share.ThreadTs == share.Ts) {
					return share.Ts, nil
				}
			}
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(time.Second):
		}
		var err error
		file, err = a.uploadInfo(ctx, file.ID)
		if err != nil {
			return "", slackError("read Slack file failed", err)
		}
	}
}

func (a *adapter) uploadInfo(ctx context.Context, fileID string) (*sdk.File, error) {
	// The user token may lack access to files the bot uploads.
	info, _, _, err := a.bot.GetFileInfoContext(ctx, fileID, 0, 0)
	var sdkErr sdk.SlackErrorResponse
	if a.reader != a.bot && errors.As(err, &sdkErr) && sdkErr.Err == "missing_scope" {
		info, _, _, err = a.reader.GetFileInfoContext(ctx, fileID, 0, 0)
	}
	return info, err
}

func (a *adapter) broadcastImages(ctx context.Context, in toolInput, blocks []sdk.Block) (string, error) {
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
	a.joinedThreads.Delete(domain.NewConversationRef(a.name, in.Channel, in.Timestamp))
	return err
}

func (a *adapter) setStatus(ctx context.Context, in toolInput) (any, error) {
	params := sdk.AgentSessionSetStatusParameters{ChannelID: in.Channel, ThreadTS: in.Thread, Status: in.Status}
	if _, err := a.bot.SetAgentSessionStatusContext(ctx, params); err != nil {
		return nil, slackError("set Slack thread status failed", err)
	}
	if in.Title != "" {
		rename := sdk.AgentSessionRenameParameters{ChannelID: in.Channel, ThreadTS: in.Thread, Title: in.Title}
		if _, err := a.bot.RenameAgentSessionContext(ctx, rename); err != nil {
			return nil, slackError("Slack thread status set but rename failed", err)
		}
	}
	return map[string]bool{"ok": true}, nil
}

const maxMarkdown = 12000

func (a *adapter) resolveMarkdown(ctx context.Context, text string) (string, mentions, error) {
	text, ms, err := a.resolveText(ctx, text)
	if err != nil {
		return "", nil, err
	}
	if utf8.RuneCountInString(text) > maxMarkdown {
		return "", nil, errors.New(prompts.Render("slack-limit", maxMarkdown))
	}
	return text, ms, nil
}

func (a *adapter) sendTool(ctx context.Context, in toolInput) (any, error) {
	choices, err := choiceBlock(in.Choices)
	if err != nil {
		return nil, err
	}
	if len(in.Paths) == 0 && in.Text == "" {
		return nil, errors.New("send requires text or paths")
	}
	text, ms, err := a.resolveMarkdown(ctx, in.Text)
	if err != nil {
		return nil, err
	}
	in.Text = text
	if err := a.verifyParticipants(ctx, in, ms); err != nil {
		return nil, err
	}
	if len(in.Paths) > 0 {
		r, err := a.upload(ctx, in, choices)
		if err != nil {
			return nil, err
		}
		return ms.report(r), nil
	}
	ref := domain.NewConversationRef(a.name, in.Channel, in.Thread)
	message := domain.OutboundMessage{Text: in.Text}
	content := sdk.MsgOptionMarkdownText(in.Text)
	if choices != nil {
		content = sdk.MsgOptionBlocks(sdk.NewMarkdownBlock("", in.Text), choices)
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
		return nil, errors.New(prompts.Render("slack-edit", nil))
	}
	text, ms, err := a.resolveMarkdown(ctx, in.Text)
	if err != nil {
		return nil, err
	}
	option := sdk.MsgOptionMarkdownText(text)
	if in.Broadcast {
		option = sdk.MsgOptionBroadcast()
	} else {
		lock := a.lockChoices(in.Channel)
		defer lock.Unlock()
		m, err := a.currentMessage(ctx, in.Channel, in.Timestamp)
		if err != nil {
			return nil, err
		}
		blocks := []sdk.Block{sdk.NewMarkdownBlock("", text)}
		for _, b := range m.Blocks.BlockSet {
			image, ok := b.(*sdk.ImageBlock)
			if ok && image.SlackFile != nil || b.ID() == choicesID || b.ID() == chosenID {
				blocks = append(blocks, b)
			}
		}
		if len(blocks) > 1 {
			option = sdk.MsgOptionBlocks(blocks...)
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
