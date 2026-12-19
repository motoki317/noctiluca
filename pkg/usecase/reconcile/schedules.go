package reconcile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/robfig/cron/v3"
)

func ValidateCron(expression string) error {
	fields := strings.Fields(expression)
	if len(fields) != 5 {
		return errors.New("cron requires exactly five fields")
	}
	_, err := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow).Parse(strings.Join(fields, " "))
	if err != nil {
		return fmt.Errorf("cron requires exactly five fields: %w", err)
	}
	return nil
}

func nextRun(expression, zone string, now time.Time) (time.Time, error) {
	if zone == "" || zone == "Local" {
		return time.Time{}, errors.New("an IANA time zone is required")
	}
	if _, err := time.LoadLocation(zone); err != nil {
		return time.Time{}, err
	}
	parsed, err := cron.ParseStandard("CRON_TZ=" + zone + " " + expression)
	if err != nil {
		return time.Time{}, err
	}
	next := parsed.Next(now)
	if next.IsZero() {
		return next, errors.New("schedule has no future occurrence")
	}
	return next, nil
}
func TaskItem(name, prompt, workdir string) domain.InboxItem {
	return domain.InboxItem{SourceKey: "task:" + uuid.NewString(), SessionKey: domain.MainSessionKey, Lane: domain.LaneTask, ReadyAt: time.Now(), Payload: domain.InboxPayload{Input: domain.UserInput{Text: prompt}, Context: domain.SessionContext{TaskName: name, Workdir: workdir}}}
}

func NextRun(s domain.Schedule) (time.Time, error) {
	next, err := nextRun(s.Cron, s.TZ, time.Now())
	if err != nil {
		return time.Time{}, fmt.Errorf("schedule %s: %w", s.Name, err)
	}
	return next, nil
}

func (r *Reconciler) Install(ctx context.Context, schedules []domain.Schedule) error {
	for _, s := range schedules {
		next, err := NextRun(s)
		if err != nil {
			return err
		}
		s.NextRun = next
		if err := r.schedules.Save(ctx, s); err != nil {
			return err
		}
	}
	return nil
}
func (r *Reconciler) Tools() []domain.Tool {
	tools := []domain.Tool{
		domain.Builtin("core", "alarm_create", r.createAlarm),
		domain.Builtin("core", "alarm_list", r.listAlarms),
		domain.Builtin("core", "alarm_delete", r.deleteAlarm),
		domain.Builtin("core", "session_rest", r.rest),
	}
	if r.model.CanCompact() {
		tools = append(tools, domain.Builtin("core", "session_compact", r.compact))
	}
	return tools
}

func (r *Reconciler) createAlarm(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	var in struct {
		Prompt, Cron, TZ string
		At               *time.Time
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Prompt) == "" {
		return nil, errors.New("empty prompt")
	}
	a := domain.Alarm{Prompt: in.Prompt, Cron: in.Cron, TZ: in.TZ}
	now := time.Now()
	if in.At != nil {
		if !in.At.After(now) {
			return nil, errors.New("at must be in the future")
		}
		a.NextRun = in.At.UTC()
	} else {
		if err := ValidateCron(a.Cron); err != nil {
			return nil, err
		}
		next, err := nextRun(a.Cron, a.TZ, now)
		if err != nil {
			return nil, err
		}
		a.NextRun = next.UTC()
	}
	id, err := r.schedules.CreateAlarm(ctx, a)
	if err != nil {
		return nil, err
	}
	r.Notify()
	return json.Marshal(map[string]any{"id": id, "next_run": a.NextRun})
}

func (r *Reconciler) listAlarms(ctx context.Context, _ json.RawMessage) (json.RawMessage, error) {
	alarms, err := r.schedules.ListAlarms(ctx)
	if err != nil {
		return nil, err
	}
	return json.Marshal(alarms)
}

func (r *Reconciler) deleteAlarm(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	var in struct{ ID int64 }
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	a, err := r.schedules.DeleteAlarm(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	return json.Marshal(a)
}
