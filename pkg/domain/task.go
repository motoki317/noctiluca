package domain

import "context"

type Task struct {
	ID   int64  `json:"id"`
	Text string `json:"text"`
}

type TaskRepository interface {
	Save(context.Context, Task) (int64, error)
	Delete(context.Context, int64) error
	List(context.Context) ([]Task, error)
}
