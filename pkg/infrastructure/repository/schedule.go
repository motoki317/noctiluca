package repository

import (
	"context"
	"database/sql"

	"github.com/motoki317/noctiluca/pkg/domain"
)

type scheduleRepository struct{ db *sql.DB }

func NewScheduleRepository(db *sql.DB) domain.ScheduleRepository { return &scheduleRepository{db: db} }

func (r *scheduleRepository) Save(ctx context.Context, schedule domain.Schedule) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO schedules(name, cron, tz, prompt, workdir, next_run) VALUES (?, ?, ?, '', '', ?)
		ON CONFLICT(name) DO UPDATE SET next_run=CASE WHEN cron=excluded.cron AND tz=excluded.tz THEN next_run ELSE excluded.next_run END, cron=excluded.cron, tz=excluded.tz`,
		schedule.Name, schedule.Cron, schedule.TZ, schedule.NextRun.UTC())
	return err
}

func (r *scheduleRepository) List(ctx context.Context) ([]domain.Schedule, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT name, cron, tz, next_run FROM schedules ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var schedules []domain.Schedule
	for rows.Next() {
		var schedule domain.Schedule
		if err := rows.Scan(&schedule.Name, &schedule.Cron, &schedule.TZ, &schedule.NextRun); err != nil {
			return nil, err
		}
		schedules = append(schedules, schedule)
	}
	return schedules, rows.Err()
}

func (r *scheduleRepository) Delete(ctx context.Context, name string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM schedules WHERE name=?`, name)
	return err
}

func (r *scheduleRepository) CreateAlarm(ctx context.Context, a domain.Alarm) (int64, error) {
	result, err := r.db.ExecContext(ctx, `INSERT INTO alarms(prompt,cron,tz,next_run) VALUES(?,?,?,?)`, a.Prompt, a.Cron, a.TZ, a.NextRun.UTC())
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

func (r *scheduleRepository) ListAlarms(ctx context.Context) ([]domain.Alarm, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id,prompt,cron,tz,next_run FROM alarms ORDER BY next_run, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	alarms := []domain.Alarm{}
	for rows.Next() {
		var a domain.Alarm
		if err := rows.Scan(&a.ID, &a.Prompt, &a.Cron, &a.TZ, &a.NextRun); err != nil {
			return nil, err
		}
		alarms = append(alarms, a)
	}
	return alarms, rows.Err()
}

func (r *scheduleRepository) DeleteAlarm(ctx context.Context, id int64) (domain.Alarm, error) {
	var a domain.Alarm
	err := r.db.QueryRowContext(ctx, `DELETE FROM alarms WHERE id=? RETURNING id,prompt,cron,tz,next_run`, id).Scan(&a.ID, &a.Prompt, &a.Cron, &a.TZ, &a.NextRun)
	return a, mapNotFound(err)
}
