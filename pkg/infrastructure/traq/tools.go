package traq

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	sdk "github.com/traPtitech/go-traq"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/util/newfile"
	"github.com/motoki317/noctiluca/prompts"
)

type toolInput struct {
	Channel string   `json:"channel"`
	Message string   `json:"message_id"`
	Quote   string   `json:"quote_message_id"`
	Text    string   `json:"text"`
	Query   string   `json:"query"`
	Limit   int32    `json:"limit"`
	Offset  int32    `json:"offset"`
	File    string   `json:"file_id"`
	Path    string   `json:"path"`
	Paths   []string `json:"paths"`
	Stamp   string   `json:"stamp"`
	Remove  bool     `json:"remove"`
}

func (a *adapter) ToolNotes(ownerDM string) string {
	return prompts.Render("traq", prompts.TraQNotes{Name: a.name, OwnerDM: ownerDM})
}

func (a *adapter) Tools() []domain.Tool {
	tool := func(name string, handler func(context.Context, toolInput) (any, error)) domain.Tool {
		t := domain.Builtin("traq", name, nil)
		t.Name = a.name + "_" + t.Name
		schema := t.Arguments()
		t.Handler = func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
			var in toolInput
			decoder := json.NewDecoder(strings.NewReader(string(raw)))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&in); err != nil {
				return nil, err
			}
			for _, value := range []string{in.Channel, in.Message, in.Quote, in.File} {
				if value != "" && !validID(value) {
					return nil, errors.New("IDs must be bare traQ IDs")
				}
			}
			if in.Limit == 0 {
				in.Limit = 20
			}
			if in.Limit < 1 || in.Limit > 100 || in.Offset < 0 || in.Offset > 2147483547 {
				return nil, errors.New("limit must be 1..100 and offset 0..2147483547")
			}
			values := map[string]string{"channel": in.Channel, "message_id": in.Message, "query": in.Query, "file_id": in.File, "path": in.Path, "stamp": in.Stamp, "text": in.Text}
			for _, key := range schema.Required {
				if strings.TrimSpace(values[key]) == "" {
					return nil, fmt.Errorf("%s is required", key)
				}
			}
			result, err := handler(ctx, in)
			if err != nil {
				if failure, ok := errors.AsType[*lookupError](err); ok && failure.toolMessage != "" {
					return nil, fmt.Errorf("%w: %.200s", err, failure.toolMessage)
				}
				return nil, err
			}
			return json.Marshal(result)
		}
		return t
	}
	return []domain.Tool{
		tool("send", a.sendTool),
		tool("edit", a.edit),
		tool("read_history", a.readHistory),
		tool("read_message", a.readMessage),
		tool("search", a.search),
		tool("download_file", a.download),
		tool("react", a.react),
	}
}

type messageView struct {
	ID          string         `json:"id"`
	User        string         `json:"user"`
	Text        string         `json:"text"`
	Time        string         `json:"time"`
	Stamps      map[string]int `json:"stamps,omitempty"`
	Channel     string         `json:"channel,omitempty"`
	ChannelName string         `json:"channel_name,omitempty"`
}

func (a *adapter) messageView(ctx context.Context, m sdk.Message, includeChannel bool) messageView {
	stamps := map[string]int{}
	for _, stamp := range m.Stamps {
		name, err := a.stampName(ctx, stamp.StampId)
		if err != nil {
			name = stamp.StampId
		}
		stamps[name] += int(stamp.Count)
	}
	view := messageView{
		ID: m.Id, User: a.displayName(ctx, m.UserId), Text: a.RenderText(ctx, m.Content),
		Time: m.CreatedAt.Local().Format(time.RFC3339), Stamps: stamps,
	}
	if includeChannel {
		view.Channel, view.ChannelName = m.ChannelId, a.channelName(ctx, m.ChannelId)
	}
	return view
}

func (a *adapter) readHistory(ctx context.Context, in toolInput) (any, error) {
	messages, response, err := a.api.MessageAPI.GetMessages(ctx, in.Channel).Limit(in.Limit).Offset(in.Offset).Order("desc").Execute()
	if err != nil {
		return nil, apiError("read traQ history", response, err)
	}
	views := make([]messageView, len(messages))
	for i, m := range messages {
		views[i] = a.messageView(ctx, m, false)
	}
	return map[string]any{"channel_name": a.channelName(ctx, in.Channel), "messages": views, "has_more": len(messages) == int(in.Limit), "next_offset": in.Offset + int32(len(messages))}, nil
}

func (a *adapter) readMessage(ctx context.Context, in toolInput) (any, error) {
	message, response, err := a.api.MessageAPI.GetMessage(ctx, in.Message).Execute()
	if err != nil {
		return nil, apiError("read traQ message", response, err)
	}
	return a.messageView(ctx, *message, true), nil
}

func (a *adapter) search(ctx context.Context, in toolInput) (any, error) {
	request := a.api.MessageAPI.SearchMessages(ctx).Word(in.Query).Limit(in.Limit).Offset(in.Offset).Sort("-createdAt")
	if in.Channel != "" {
		request = request.In(in.Channel)
	}
	result, response, err := request.Execute()
	if err != nil {
		return nil, apiError("search traQ messages", response, err)
	}
	views := make([]messageView, len(result.Hits))
	for i, m := range result.Hits {
		views[i] = a.messageView(ctx, m, true)
	}
	return map[string]any{"messages": views, "total": result.TotalHits, "next_offset": in.Offset + int32(len(result.Hits))}, nil
}

func (a *adapter) download(ctx context.Context, in toolInput) (any, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, a.config.Origin+"/api/v3/files/"+in.File, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+a.config.AccessToken)
	client := *a.files.GetConfig().HTTPClient
	// With S3 storage, traQ redirects to a signed URL. The storage must not get the token, also on the same host.
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) > 1 {
			return http.ErrUseLastResponse
		}
		next.Header.Del("Authorization")
		return nil
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, apiError("download traQ file", response, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, apiError("download traQ file", response, nil)
	}
	writing := false
	err = newfile.Write(in.Path, func(out io.Writer) error {
		writing = true
		_, err := io.Copy(out, response.Body)
		return err
	})
	if err != nil {
		if writing {
			return nil, errors.New("download traQ file failed while writing bytes")
		}
		return nil, err
	}
	return map[string]string{"path": in.Path, "id": in.File}, nil
}

func (a *adapter) edit(ctx context.Context, in toolInput) (any, error) {
	if err := validateText(in.Text); err != nil {
		return nil, err
	}
	if err := a.checkMentions(ctx, in.Text); err != nil {
		return nil, err
	}
	response, err := a.api.MessageAPI.EditMessage(ctx, in.Message).PostMessageRequest(embeddedPost(in.Text)).Execute()
	if err != nil {
		return nil, apiError("edit traQ message", response, err)
	}
	message, response, err := a.api.MessageAPI.GetMessage(ctx, in.Message).Execute()
	if err != nil {
		return nil, apiError("edited traQ message but reading mentions", response, err)
	}
	result := map[string]any{"ok": true}
	a.reportMentions(ctx, result, message.Content)
	return result, nil
}

func (a *adapter) react(ctx context.Context, in toolInput) (any, error) {
	stamps, response, err := a.api.StampAPI.GetStamps(ctx).Execute()
	if err != nil {
		return nil, apiError("resolve traQ stamp", response, err)
	}
	name := strings.Trim(in.Stamp, ":")
	for _, stamp := range stamps {
		if stamp.Name != name {
			continue
		}
		operation := "add traQ stamp"
		if in.Remove {
			operation = "remove traQ stamp"
			response, err = a.api.MessageAPI.RemoveMessageStamp(ctx, in.Message, stamp.Id).Execute()
		} else {
			response, err = a.api.MessageAPI.AddMessageStamp(ctx, in.Message, stamp.Id).PostMessageStampRequest(*sdk.NewPostMessageStampRequest(1)).Execute()
		}
		if err != nil {
			return nil, apiError(operation, response, err)
		}
		return map[string]bool{"ok": true}, nil
	}
	return nil, fmt.Errorf("unknown traQ stamp %q", name)
}

func (a *adapter) sendTool(ctx context.Context, in toolInput) (any, error) {
	if in.Path != "" || in.Paths != nil && (len(in.Paths) == 0 || len(in.Paths) > 10) {
		return nil, errors.New("paths must contain 1 to 10 files")
	}
	if len(in.Paths) == 0 && strings.TrimSpace(in.Text) == "" {
		return nil, errors.New("send requires text or paths")
	}
	ref := domain.NewConversationRef(a.name, in.Channel, in.Quote)
	message := domain.OutboundMessage{Text: in.Text}
	var uploads []*os.File
	for _, path := range in.Paths {
		file, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		stat, err := file.Stat()
		if err != nil {
			return nil, err
		}
		if !stat.Mode().IsRegular() || stat.Size() == 0 {
			return nil, fmt.Errorf("%s: upload requires a nonempty regular file", path)
		}
		uploads = append(uploads, file)
		// File IDs are UUIDs, so the final URL length is known before upload.
		message.Attachments = append(message.Attachments, domain.Attachment{Ref: "00000000-0000-0000-0000-000000000000"})
	}
	if _, _, err := a.messageText(ref, message); err != nil {
		return nil, err
	}
	if err := a.checkMentions(ctx, in.Text); err != nil {
		return nil, err
	}
	var files []map[string]string
	failure := func(err error) error {
		if len(files) == 0 {
			return err
		}
		var uploaded []string
		for i, file := range files {
			uploaded = append(uploaded, fmt.Sprintf("%q (%s)", in.Paths[i], file["id"]))
		}
		return fmt.Errorf("already uploaded %s: %w", strings.Join(uploaded, ", "), err)
	}
	for i, file := range uploads {
		info, response, err := a.files.FileAPI.PostFile(ctx).File(file).ChannelId(in.Channel).Execute()
		if err != nil {
			return nil, failure(apiError("upload traQ file", response, err))
		}
		message.Attachments[i] = domain.Attachment{Ref: info.Id, Name: info.Name, MIMEType: info.Mime}
		files = append(files, map[string]string{"id": info.Id, "url": a.fileURL(info.Id)})
	}
	posted, err := a.post(ctx, ref, message)
	if err != nil {
		return nil, failure(err)
	}
	if err := a.history.SaveOutbound(ctx, domain.SentMessage{ID: posted.Id, Conversation: ref, Message: message, SentAt: time.Now()}); err != nil {
		return nil, errors.New("posted to traQ but history recording failed")
	}
	result := map[string]any{"id": posted.Id, "channel_name": a.channelName(ctx, in.Channel)}
	a.reportMentions(ctx, result, posted.Content)
	if len(files) > 0 {
		result["files"] = files
	}
	return result, nil
}
