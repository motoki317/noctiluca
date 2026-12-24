// Claude CLI protocol reference: OpenClaw (MIT), https://github.com/openclaw/openclaw.
// Go reimplementation. Provenance and license notice: THIRD_PARTY_NOTICES.md.

package claude

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/motoki317/noctiluca/pkg/domain"
)

const authRemedy = "check `claude auth status`; run `claude /login` if the login expired"

var causeIdentifier = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)

type frame struct {
	Result          string   `json:"result"`
	Errors          []string `json:"errors"`
	TerminalReason  string   `json:"terminal_reason"`
	APIError        string   `json:"api_error"`
	APIErrorStatus  *int     `json:"api_error_status"`
	Type            string   `json:"type"`
	Subtype         string   `json:"subtype"`
	SessionID       string   `json:"session_id"`
	ParentToolUseID string   `json:"parent_tool_use_id"`
	State           string   `json:"state"`
	CommandUUID     string   `json:"command_uuid"`
	Status          string   `json:"status"`
	Summary         string   `json:"summary"`
	TaskID          string   `json:"task_id"`
	ParentTaskID    string   `json:"parent_task_id"`
	UUID            string   `json:"uuid"`
	LocalCommand    string   `json:"local_command"`
	CompactResult   string   `json:"compact_result"`
	CompactMetadata struct {
		PreTokens  int `json:"pre_tokens"`
		PostTokens int `json:"post_tokens"`
	} `json:"compact_metadata"`
	IsBackgrounded bool `json:"is_backgrounded"`
	Tasks          []struct {
		TaskID string `json:"task_id"`
	} `json:"tasks"`
	IsError   bool   `json:"is_error"`
	RequestID string `json:"request_id"`
	Request   struct {
		Subtype string          `json:"subtype"`
		Input   json.RawMessage `json:"input"`
	} `json:"request"`
	Response struct {
		Subtype   string `json:"subtype"`
		RequestID string `json:"request_id"`
	} `json:"response"`
	Event struct {
		Type  string `json:"type"`
		Delta struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"delta"`
	} `json:"event"`
	Message message        `json:"message"`
	Content []contentBlock `json:"-"`
}

type message struct {
	Content json.RawMessage `json:"content"`
	Usage   *usage          `json:"usage"`
}

type usage struct {
	InputTokens              int `json:"input_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
}

type contentBlock struct {
	Type      string          `json:"type"`
	IsError   bool            `json:"is_error"`
	ToolUseID string          `json:"tool_use_id"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	Content   json.RawMessage `json:"content"`
}

func (f frame) failedResult() bool {
	return f.Type == "result" && (f.IsError || strings.HasPrefix(f.Subtype, "error"))
}

func (f frame) resultError() error {
	subtype := f.Subtype
	if !strings.HasPrefix(subtype, "error") {
		subtype = ""
	}
	var causes []string
	for _, value := range []string{subtype, f.TerminalReason, f.APIError} {
		if causeIdentifier.MatchString(value) {
			causes = append(causes, value)
		}
	}
	if f.APIErrorStatus != nil {
		causes = append(causes, fmt.Sprintf("HTTP %d", *f.APIErrorStatus))
	}
	detail := strings.Join(causes, " ")
	if detail == "" {
		detail = authRemedy
	} else if f.APIErrorStatus != nil && *f.APIErrorStatus == 401 ||
		f.APIErrorStatus == nil && !causeIdentifier.MatchString(f.APIError) && !causeIdentifier.MatchString(subtype) {
		detail += "; " + authRemedy
	}
	return errors.New("claude turn failed: " + detail)
}

func parseFrame(data []byte) (frame, error) {
	var f frame
	if err := json.Unmarshal(data, &f); err != nil || f.Type == "" {
		return f, errors.New("invalid claude stream frame")
	}
	// The CLI replays user text as a string. Tool results arrive as user content blocks.
	if f.Type == "assistant" || (f.Type == "user" && len(f.Message.Content) > 0 && f.Message.Content[0] == '[') {
		if err := json.Unmarshal(f.Message.Content, &f.Content); err != nil {
			return f, errors.New("invalid claude message content")
		}
	}
	return f, nil
}

type parser struct {
	active      bool
	command     string
	tasks       map[string]struct{}
	parents     map[string]string // the parent of each running task, including foreground tasks
	compactUUID string
	compacting  bool
}

func (p *parser) consumesCompactionFrame(f frame) bool {
	if f.Type == "command_lifecycle" && f.CommandUUID == p.compactUUID && p.compactUUID != "" {
		if f.State == "started" {
			p.compacting = true
		}
		return true
	}
	if f.Type == "user" && p.compacting {
		return true
	}
	if f.Type == "result" && f.LocalCommand == "compact" && p.compactUUID != "" {
		p.compacting = false
		p.compactUUID = ""
		return true
	}
	if p.compacting && f.ParentToolUseID == "" && (f.Type == "stream_event" || f.Type == "assistant") {
		return true
	}
	return false
}

func (p *parser) events(f frame, pending map[string]int64) []domain.ModelEvent {
	if p.consumesCompactionFrame(f) {
		return nil
	}
	var events []domain.ModelEvent
	start := func() {
		if !p.active {
			p.active = true
			events = append(events, domain.ModelEvent{Kind: domain.ModelEventTurnStarted})
		}
	}
	switch f.Type {
	case "command_lifecycle":
		inputID, found := pending[f.CommandUUID]
		if f.State == "started" {
			p.command = f.CommandUUID
			start()
			if found {
				delete(pending, f.CommandUUID)
				events = append(events, domain.ModelEvent{Kind: domain.ModelEventInputStarted, InputID: inputID})
			}
		}
		if terminalCommand(f.State) && f.CommandUUID == p.command {
			p.active = false
		}
		if found && (f.State == "refused" || f.State == "discarded" || f.State == "cancelled") {
			delete(pending, f.CommandUUID)
			events = append(events, domain.ModelEvent{Kind: domain.ModelEventInputRefused, InputID: inputID, Err: fmt.Errorf("claude input %s", f.State)})
		}
	case "stream_event":
		if f.ParentToolUseID != "" {
			break
		}
		if f.Event.Type == "message_start" {
			start()
		}
		if f.Event.Type == "content_block_delta" && f.Event.Delta.Type == "text_delta" {
			events = append(events, domain.ModelEvent{Kind: domain.ModelEventText, Text: f.Event.Delta.Text})
		}
	case "user":
		for _, c := range f.Content {
			if c.Type == "tool_result" && c.IsError {
				events = append(events, domain.ModelEvent{Kind: domain.ModelEventToolResult, ToolCall: &domain.ToolCall{ID: c.ToolUseID}, Err: toolResultError(c.Content)})
			}
		}
	case "assistant":
		if f.ParentToolUseID != "" {
			break
		}
		start()
		// Take tool calls from this frame, where their inputs are complete. Its text already arrived as deltas.
		for _, c := range f.Content {
			if c.Type == "tool_use" {
				events = append(events, domain.ModelEvent{Kind: domain.ModelEventToolCall, ToolCall: &domain.ToolCall{ID: c.ID, Name: c.Name, Input: c.Input}})
			}
		}
	case "system":
		switch f.Subtype {
		case "background_tasks_changed":
			p.tasks = make(map[string]struct{}, len(f.Tasks))
			for _, task := range f.Tasks {
				p.tasks[task.TaskID] = struct{}{}
			}
		case "task_started":
			if p.parents == nil {
				p.parents = make(map[string]string)
			}
			p.parents[f.TaskID] = f.ParentTaskID
			if !f.IsBackgrounded {
				break
			}
			if p.tasks == nil {
				p.tasks = make(map[string]struct{})
			}
			p.tasks[f.TaskID] = struct{}{}
		case "task_notification":
			_, parentRunning := p.parents[p.parents[f.TaskID]]
			delete(p.tasks, f.TaskID)
			delete(p.parents, f.TaskID)
			events = append(events, domain.ModelEvent{Kind: domain.ModelEventBackgroundDone, Text: fmt.Sprintf("%s (%s): %s", f.TaskID, f.Status, f.Summary)})
			// The CLI gives the result to the subagent that started the task while that subagent runs.
			// Otherwise it starts a main turn by itself, without input.
			if !parentRunning {
				p.command = ""
				start()
			}
		}
	// Only result ends a turn. message_stop also appears between tool calls.
	case "result":
		if f.failedResult() {
			// CLI error bodies can contain prompts, credentials, or tool output.
			events = append(events, domain.ModelEvent{Kind: domain.ModelEventError, Err: f.resultError()})
			f.Result = ""
		}
		events = append(events, domain.ModelEvent{Kind: domain.ModelEventTurnFinished, Text: f.Result})
		p.active = false
	}
	return events
}

func toolResultError(content json.RawMessage) error {
	var text string
	if json.Unmarshal(content, &text) != nil {
		var blocks []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal(content, &blocks) == nil {
			var parts []string
			for _, block := range blocks {
				if block.Type == "text" {
					parts = append(parts, block.Text)
				}
			}
			text = strings.Join(parts, "\n")
		}
	}
	text = strings.TrimSpace(text)
	if text == "" {
		text = "model tool failed"
	}
	return errors.New(text)
}

func terminalCommand(state string) bool {
	return state == "completed" || state == "refused" || state == "discarded" || state == "cancelled"
}
