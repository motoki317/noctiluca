package repository

import (
	"context"
	"database/sql"

	"github.com/motoki317/noctiluca/pkg/domain"
)

type taskRepository struct{ db *sql.DB }

func NewTaskRepository(db *sql.DB) domain.TaskRepository { return &taskRepository{db} }

func (r *taskRepository) Save(ctx context.Context, task domain.Task) (int64, error) {
	if task.ID == 0 {
		result, err := r.db.ExecContext(ctx, `INSERT INTO tasks(text) VALUES(?)`, task.Text)
		if err != nil {
			return 0, err
		}
		return result.LastInsertId()
	}
	err := changedTask(r.db.ExecContext(ctx, `UPDATE tasks SET text=? WHERE id=?`, task.Text, task.ID))
	return task.ID, err
}

func (r *taskRepository) Delete(ctx context.Context, id int64) error {
	return changedTask(r.db.ExecContext(ctx, `DELETE FROM tasks WHERE id=?`, id))
}

func changedTask(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return domain.ErrNotFound
	}
	return err
}

func (r *taskRepository) List(ctx context.Context) ([]domain.Task, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id,text FROM tasks ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tasks := []domain.Task{}
	for rows.Next() {
		var task domain.Task
		if err := rows.Scan(&task.ID, &task.Text); err != nil {
			return nil, err
		}
		tasks = append(tasks, task)
	}
	return tasks, rows.Err()
}
