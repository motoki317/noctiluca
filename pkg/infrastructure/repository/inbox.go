package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/motoki317/noctiluca/pkg/domain"
)

type inboxRepository struct{ db *sql.DB }

func NewInboxRepository(db *sql.DB) domain.InboxRepository { return &inboxRepository{db} }

const unusedInboxActor = "owner"

var unusedInboxDeadline time.Time

func insertInbox(ctx context.Context, db executor, item domain.InboxItem) (sql.Result, error) {
	raw, err := json.Marshal(item.Payload)
	if err != nil {
		return nil, err
	}
	if item.Status == "" {
		item.Status = domain.InboxPending
	}
	return db.ExecContext(ctx, `INSERT INTO inbox(source_key,session_key,actor,payload,ready_at,lane,status,retry_at,deadline) VALUES(?,?,?,?,?,?,?,?,?) ON CONFLICT(source_key) DO NOTHING`, item.SourceKey, item.SessionKey, unusedInboxActor, string(raw), item.ReadyAt.UTC(), item.Lane, item.Status, item.RetryAt.UTC(), unusedInboxDeadline)
}
func (r *inboxRepository) Enqueue(ctx context.Context, item domain.InboxItem) (int64, error) {
	result, err := insertInbox(ctx, r.db, item)
	if err != nil {
		return 0, err
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		return 0, err
	}
	return result.LastInsertId()
}
func (r *inboxRepository) Receive(ctx context.Context, event domain.InboundEvent, item domain.InboxItem) (bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	result, err := insertInbox(ctx, tx, item)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	if n > 0 {
		if err := saveInbound(ctx, tx, event); err != nil {
			return false, err
		}
	}
	return n > 0, tx.Commit()
}
func (r *inboxRepository) Active(ctx context.Context) ([]domain.InboxItem, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id,source_key,session_key,payload,ready_at,lane,status,attempts,retry_at,last_error FROM inbox WHERE status IN ('pending','dispatched') ORDER BY ready_at,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []domain.InboxItem
	for rows.Next() {
		var item domain.InboxItem
		var raw string
		if err := rows.Scan(&item.ID, &item.SourceKey, &item.SessionKey, &raw, &item.ReadyAt, &item.Lane, &item.Status, &item.Attempts, &item.RetryAt, &item.LastError); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &item.Payload); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
func (r *inboxRepository) Claim(ctx context.Context, id int64) (bool, error) {
	result, err := r.db.ExecContext(ctx, `UPDATE inbox SET status='dispatched' WHERE id=? AND status='pending'`, id)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}
func (r *inboxRepository) Fail(ctx context.Context, id int64, failure string, maxAttempts int, retryAt time.Time) (bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var status domain.InboxStatus
	var key domain.SessionKey
	var attempts int
	// Nothing else reports a lost owner notice, so a notice never becomes dead.
	err = tx.QueryRowContext(ctx, `UPDATE inbox SET attempts=attempts+1,status=CASE WHEN attempts+1>=? AND session_key NOT LIKE ? THEN 'dead' ELSE 'pending' END,retry_at=?,last_error=? WHERE id=? AND status='dispatched' RETURNING status,session_key,attempts`, maxAttempts, domain.NoticeSessionPrefix+"%", retryAt.UTC(), failure, id).Scan(&status, &key, &attempts)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if status == domain.InboxDead {
		if err := insertOwnerNotice(ctx, tx, fmt.Sprintf("failure:%d", id), fmt.Sprintf("Work item %d for %s failed after %d attempts: %s", id, key, attempts, failure)); err != nil {
			return false, err
		}
	}
	return status == domain.InboxDead, tx.Commit()
}

func insertOwnerNotice(ctx context.Context, db executor, source, text string) error {
	_, err := insertInbox(ctx, db, domain.NewOwnerNotice(source, text))
	return err
}
func (r *inboxRepository) Fire(ctx context.Context, schedule domain.Schedule, next time.Time, item *domain.InboxItem) error {
	return r.fire(ctx, item, `UPDATE schedules SET next_run=? WHERE name=? AND next_run=?`, next.UTC(), schedule.Name, schedule.NextRun.UTC())
}

func (r *inboxRepository) FireAlarm(ctx context.Context, a domain.Alarm, next time.Time, item domain.InboxItem) error {
	if next.IsZero() {
		return r.fire(ctx, &item, `DELETE FROM alarms WHERE id=? AND next_run=?`, a.ID, a.NextRun.UTC())
	}
	return r.fire(ctx, &item, `UPDATE alarms SET next_run=? WHERE id=? AND next_run=?`, next.UTC(), a.ID, a.NextRun.UTC())
}

func (r *inboxRepository) fire(ctx context.Context, item *domain.InboxItem, query string, args ...any) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n > 0 && item != nil {
		if _, err := insertInbox(ctx, tx, *item); err != nil {
			return err
		}
	}
	return tx.Commit()
}

type watchRepository struct{ db *sql.DB }

func NewWatchRepository(db *sql.DB) domain.WatchRepository { return &watchRepository{db} }
func (r *watchRepository) Add(ctx context.Context, w domain.Watch) (int64, error) {
	raw, err := json.Marshal(w.Item)
	if err != nil {
		return 0, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `INSERT INTO watches(command,cwd,item) VALUES(?,?,?)`, w.Command, w.CWD, string(raw))
	if err != nil {
		return 0, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO watch_deadlines(watch_id,deadline) VALUES(?,?)`, id, w.Deadline.UTC()); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}
func (r *watchRepository) Unfinished(ctx context.Context) ([]domain.Watch, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id,command,cwd,item,deadline FROM watches LEFT JOIN watch_deadlines ON id=watch_id WHERE outcome IS NULL ORDER BY deadline, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	watches := []domain.Watch{}
	for rows.Next() {
		var w domain.Watch
		var deadline sql.NullTime
		var raw string
		if err := rows.Scan(&w.ID, &w.Command, &w.CWD, &raw, &deadline); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &w.Item); err != nil {
			return nil, err
		}
		w.Deadline = deadline.Time
		watches = append(watches, w)
	}
	return watches, rows.Err()
}
func (r *watchRepository) Complete(ctx context.Context, id int64, outcome string, at time.Time) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var raw string
	err = tx.QueryRowContext(ctx, `UPDATE watches SET outcome=? WHERE id=? AND outcome IS NULL RETURNING item`, outcome, id).Scan(&raw)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	var item domain.InboxItem
	if err = json.Unmarshal([]byte(raw), &item); err != nil {
		return err
	}
	item.SourceKey = fmt.Sprintf("watch:%d", id)
	item.Payload.Input.Text = outcome
	item.ReadyAt = at
	if _, err := insertInbox(ctx, tx, item); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *inboxRepository) Delivered(ctx context.Context, id int64, session domain.Session) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE inbox SET status='done' WHERE id=? AND status='dispatched'`, id); err != nil {
		return err
	}
	if err := saveSession(ctx, tx, session); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *inboxRepository) Reject(ctx context.Context, id int64, reason string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE inbox SET status='dead',last_error=? WHERE id=? AND status IN ('pending','dispatched')`, reason, id)
	return err
}

func (r *inboxRepository) Defer(ctx context.Context, id int64, retryAt time.Time) error {
	_, err := r.db.ExecContext(ctx, `UPDATE inbox SET status='pending',retry_at=? WHERE id=? AND status='dispatched'`, retryAt.UTC(), id)
	return err
}

func (r *watchRepository) Delete(ctx context.Context, id int64) (domain.Watch, error) {
	var w domain.Watch
	var deadline sql.NullTime
	err := r.db.QueryRowContext(ctx, `UPDATE watches SET outcome='deleted' WHERE id=? AND outcome IS NULL
 RETURNING id,command,cwd,(SELECT deadline FROM watch_deadlines WHERE watch_id=watches.id)`, id).Scan(&w.ID, &w.Command, &w.CWD, &deadline)
	w.Deadline = deadline.Time
	return w, mapNotFound(err)
}
