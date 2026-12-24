package repository

import (
	"context"
	"time"

	"github.com/motoki317/noctiluca/pkg/domain"
)

const pruneBatch = 500

// The oldest ids are the oldest events, and recorded_at has no index of its own.
const pruneModelEvents = `DELETE FROM model_events
	WHERE id IN (SELECT id FROM model_events ORDER BY id LIMIT ?) AND recorded_at<?`

// Some finished items are still read at any age: the source key of an owner notice keeps the notice from being sent
// again, a repeated Idempotency-Key of an event is dropped permanently, and Interrupt reads the status of the input
// that opened the current turn.
const pruneInbox = `DELETE FROM inbox WHERE id IN (
	SELECT id FROM inbox WHERE status IN ('done','dead') AND ready_at<? AND session_key NOT GLOB ? AND source_key NOT GLOB 'events/*'
		AND id NOT IN (SELECT ifnull(json_extract(turn_json,'$.InputID'),0) FROM sessions)
	LIMIT ?)`

func (r *inboxRepository) Prune(ctx context.Context, before time.Time) (bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var deleted int64
	for _, statement := range []struct {
		query string
		args  []any
	}{
		{pruneModelEvents, []any{pruneBatch, before.UTC()}},
		{pruneInbox, []any{before.UTC(), domain.NoticeSessionPrefix + "*", pruneBatch}},
	} {
		result, err := tx.ExecContext(ctx, statement.query, statement.args...)
		if err != nil {
			return false, err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return false, err
		}
		deleted += n
	}
	return deleted > 0, tx.Commit()
}
