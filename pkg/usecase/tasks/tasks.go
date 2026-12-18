package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/prompts"
)

func Tools(repo domain.TaskRepository) []domain.Tool {
	return []domain.Tool{
		domain.Builtin("core", "task_add", func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
			var in struct {
				ID   *int64 `json:"id"`
				Text string `json:"text"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			if utf8.RuneCountInString(in.Text) > 1000 {
				return nil, errors.New("task text exceeds 1000 characters; keep details at the link")
			}
			task := domain.Task{Text: strings.TrimSpace(in.Text)}
			if task.Text == "" {
				return nil, errors.New("task text is required")
			}
			if in.ID != nil {
				if *in.ID <= 0 {
					return nil, domain.ErrNotFound
				}
				task.ID = *in.ID
			}
			id, err := repo.Save(ctx, task)
			if err != nil {
				return nil, err
			}
			return json.Marshal(map[string]int64{"id": id})
		}),
		domain.Builtin("core", "task_delete", func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
			var in struct {
				ID int64 `json:"id"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			if err := repo.Delete(ctx, in.ID); err != nil {
				return nil, err
			}
			return json.Marshal(in)
		}),
		domain.Builtin("core", "task_list", func(ctx context.Context, _ json.RawMessage) (json.RawMessage, error) {
			tasks, err := repo.List(ctx)
			if err != nil {
				return nil, err
			}
			return json.Marshal(tasks)
		}),
	}
}

func Reminder(repo domain.TaskRepository) func(context.Context) (string, error) {
	return func(ctx context.Context) (string, error) {
		list, err := repo.List(ctx)
		if err != nil || len(list) == 0 {
			return "", err
		}
		for i := range list {
			list[i].Text = strings.Join(strings.Fields(list[i].Text), " ")
		}
		return prompts.Render("task-reminder", list), nil
	}
}
