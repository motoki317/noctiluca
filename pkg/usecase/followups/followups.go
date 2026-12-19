package followups

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/prompts"
)

func field(value string) (string, error) {
	if utf8.RuneCountInString(value) > 1000 {
		return "", errors.New("followup field exceeds 1000 characters")
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return "", errors.New("followup fields must not be blank")
	}
	return value, nil
}

func Tools(repo domain.FollowupRepository) []domain.Tool {
	return []domain.Tool{
		domain.Builtin("core", "followup_create", func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
			var in domain.Followup
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			request, err := field(in.Request)
			if err != nil {
				return nil, err
			}
			next, err := field(in.Next)
			if err != nil {
				return nil, err
			}
			id, err := repo.Create(ctx, request, next)
			if err != nil {
				return nil, err
			}
			return json.Marshal(map[string]int64{"id": id})
		}),
		domain.Builtin("core", "followup_update", func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
			var in domain.Followup
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			next, err := field(in.Next)
			if err != nil {
				return nil, err
			}
			if err := repo.UpdateNext(ctx, in.ID, next); err != nil {
				return nil, err
			}
			return json.Marshal(map[string]int64{"id": in.ID})
		}),
		domain.Builtin("core", "followup_delete", func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
			var in domain.Followup
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			entry, err := repo.Delete(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			return json.Marshal(entry)
		}),
		domain.Builtin("core", "followup_list", func(ctx context.Context, _ json.RawMessage) (json.RawMessage, error) {
			followups, err := repo.List(ctx)
			if err != nil {
				return nil, err
			}
			return json.Marshal(followups)
		}),
	}
}

func Reminder(repo domain.FollowupRepository) func(context.Context) (string, error) {
	return func(ctx context.Context) (string, error) {
		list, err := repo.List(ctx)
		if err != nil || len(list) == 0 {
			return "", err
		}
		for i := range list {
			list[i].Request = strings.Join(strings.Fields(list[i].Request), " ")
			list[i].Next = strings.Join(strings.Fields(list[i].Next), " ")
		}
		return prompts.Render("followup-reminder", list), nil
	}
}
