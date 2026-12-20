package repository

import (
	"context"
	"encoding/json"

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
