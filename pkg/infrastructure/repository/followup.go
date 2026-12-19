package repository

import (
	"context"
	"database/sql"

	"github.com/motoki317/noctiluca/pkg/domain"
)

type followupRepository struct{ db *sql.DB }

func NewFollowupRepository(db *sql.DB) domain.FollowupRepository { return &followupRepository{db} }

func (r *followupRepository) Create(ctx context.Context, request, next string) (int64, error) {
	result, err := r.db.ExecContext(ctx, `INSERT INTO followups(request,next) VALUES(?,?)`, request, next)
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

func (r *followupRepository) UpdateNext(ctx context.Context, id int64, next string) error {
	return mapNotFound(r.db.QueryRowContext(ctx, `UPDATE followups SET next=? WHERE id=? RETURNING id`, next, id).Scan(&id))
}

func (r *followupRepository) Delete(ctx context.Context, id int64) (domain.Followup, error) {
	var f domain.Followup
	err := r.db.QueryRowContext(ctx, `DELETE FROM followups WHERE id=? RETURNING id,request,next`, id).Scan(&f.ID, &f.Request, &f.Next)
	return f, mapNotFound(err)
}

func (r *followupRepository) List(ctx context.Context) ([]domain.Followup, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id,request,next FROM followups ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	followups := []domain.Followup{}
	for rows.Next() {
		var followup domain.Followup
		if err := rows.Scan(&followup.ID, &followup.Request, &followup.Next); err != nil {
			return nil, err
		}
		followups = append(followups, followup)
	}
	return followups, rows.Err()
}
