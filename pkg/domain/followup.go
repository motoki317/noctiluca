package domain

import "context"

type Followup struct {
	ID      int64  `json:"id"`
	Request string `json:"request"`
	Next    string `json:"next"`
}

type FollowupRepository interface {
	Create(context.Context, string, string) (int64, error)
	UpdateNext(context.Context, int64, string) error
	Delete(context.Context, int64) (Followup, error)
	List(context.Context) ([]Followup, error)
}
