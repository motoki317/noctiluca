package repository

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/motoki317/noctiluca/pkg/domain"
)

func (r *eventRepository) SaveModel(ctx context.Context, record domain.ModelRecord) error {
	return saveModel(ctx, r.db, record)
}

func saveModel(ctx context.Context, db executor, record domain.ModelRecord) error {
	call, err := json.Marshal(record.Event.ToolCall)
	if err != nil {
		return err
	}
	message := ""
	if record.Event.Err != nil {
		message = record.Event.Err.Error()
	}
	_, err = db.ExecContext(ctx, `INSERT INTO model_events(session_key, kind, text, tool_call, error, recorded_at) VALUES (?, ?, ?, ?, ?, ?)`,
		record.SessionKey, record.Event.Kind, record.Event.Text, string(call), message, record.RecordedAt.UTC())
	return err
}

func (r *eventRepository) LastMemoryReads(ctx context.Context, dir string, paths []string) (map[string]time.Time, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	// Matching the directory and file separately catches reads after cd, at the cost of counting maintenance commands too.
	encodedDir := jsonStringContent(dir)
	root := encodedDir + "/"
	rows, err := r.db.QueryContext(ctx, `SELECT tool_call, recorded_at FROM model_events
		WHERE kind=? AND instr(tool_call, ?) > 0`, domain.ModelEventToolCall, encodedDir)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	needles := make([]string, len(paths))
	for i, path := range paths {
		needles[i] = jsonStringContent(path)
	}
	reads := make(map[string]time.Time)
	for rows.Next() {
		var call string
		var at time.Time
		if err := rows.Scan(&call, &at); err != nil {
			return nil, err
		}
		for i, needle := range needles {
			if mentionsMemoryPath(call, root, needle) && !at.Before(reads[paths[i]]) {
				reads[paths[i]] = at
			}
		}
	}
	return reads, rows.Err()
}

func jsonStringContent(s string) string {
	encoded, _ := json.Marshal(s)
	return string(encoded[1 : len(encoded)-1])
}

// A nested copy or backup must not keep an unread page out of review.
func mentionsMemoryPath(call, root, path string) bool {
	alphanumeric := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	for start := 0; start < len(call); {
		i := strings.Index(call[start:], path)
		if i < 0 {
			return false
		}
		i += start
		start = i + 1
		before, after := call[:i], call[i+len(path):]
		prev, _ := utf8.DecodeLastRuneInString(before)
		if !strings.HasSuffix(before, root) && (alphanumeric(prev) || strings.ContainsRune("._-/~", prev)) {
			continue
		}
		next, _ := utf8.DecodeRuneInString(after)
		if strings.ContainsRune("_-/", next) {
			continue
		}
		if next == '.' {
			next, _ = utf8.DecodeRuneInString(after[1:])
		}
		if !alphanumeric(next) {
			return true
		}
	}
	return false
}
