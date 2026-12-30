package reminders

import (
	"context"
	"fmt"
	"strings"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/notifications"
	"aphel/contracts/tasks"
	"aphel/jobs"
	"aphel/module"
	"aphel/period"
)

const (
	grace        = 24 * time.Hour
	mostPerRun   = 1000
	morningHour  = 8
	defaultTitle = "Lembrete"
)

type due struct {
	id       string
	userID   string
	record   *change.Ref
	note     *string
	remindAt time.Time
}

func deliverDue(ctx context.Context, _ jobs.Reserved) error {
	now := clock.Now()
	if err := deliverTasks(ctx, now); err != nil {
		return err
	}
	found, err := findDue(ctx, now.Add(-grace), now)
	if err != nil || len(found) == 0 {
		return err
	}
	directory, err := notifications.FindDirectory(ctx)
	if err != nil {
		return err
	}
	for index := range found {
		intent, err := found[index].intent(ctx, directory)
		if err != nil {
			return err
		}
		if _, err := notifications.Dispatch(ctx, *intent); err != nil {
			return err
		}
		if err := markSent(ctx, &found[index], now); err != nil {
			return err
		}
	}
	return nil
}

func deliverTasks(ctx context.Context, now time.Time) error {
	source, enabled, err := module.Provider[tasks.Reminders](ctx)
	if err != nil || !enabled {
		return err
	}
	found, err := source.Due(ctx, now.Add(-grace), now, mostPerRun)
	if err != nil {
		return err
	}
	for index := range found {
		task := &found[index]
		if _, err := notifications.Dispatch(ctx, notifications.Intent{
			Recipient: task.OwnerID, Kind: tasks.NoticeTaskDue, Title: task.Title, Record: &change.Ref{Type: tasks.Record, ID: task.ID},
			Data:      map[string]any{"window": "reminder", "minutes_before": task.MinutesBefore, "due_at": clock.Text(task.DueAt)},
			DedupeKey: fmt.Sprintf("task_reminder:%s:%d", task.ID, task.At.Unix()),
		}); err != nil {
			return err
		}
		if err := source.Sent(ctx, task, now); err != nil {
			return err
		}
	}
	return nil
}

func (d *due) intent(ctx context.Context, directory notifications.Directory) (*notifications.Intent, error) {
	link := tasksURL
	intent := &notifications.Intent{
		Recipient: d.userID, Kind: notice, Title: defaultTitle, Link: &link, DedupeKey: fmt.Sprintf("reminder:%s:%d", d.id, d.remindAt.Unix()),
		Data: map[string]any{"reminder_id": d.id, "remind_at": clock.Text(d.remindAt)},
	}
	if d.note != nil {
		intent.Title = *d.note
	}
	if d.record != nil {
		readable, err := directory.CanRead(ctx, d.userID, *d.record)
		if err != nil {
			return nil, err
		}
		if readable {
			summary, err := directory.RecordSummary(ctx, *d.record)
			if err != nil {
				return nil, err
			}
			intent.Record, intent.Link = d.record, nil
			if summary != nil && strings.TrimSpace(summary.Title) != "" {
				intent.Title, intent.Body = summary.Title, d.note
				return intent, nil
			}
		}
	}
	if d.note == nil {
		intent.Localized = &notifications.Localized{DefaultReminder: true}
	}
	return intent, nil
}

func announceToday(ctx context.Context, _ jobs.Reserved) error {
	directory, err := notifications.FindDirectory(ctx)
	if err != nil {
		return err
	}
	zone, err := directory.Zone(ctx)
	if err != nil {
		return err
	}
	now := clock.Now()
	if now.In(zone).Hour() != morningHour {
		return nil
	}
	today := period.LocalDay(now, zone)
	found, err := directory.OpenTasksDue(ctx, nil, now, period.StartOfDay(zone, today.AddDate(0, 0, 1)))
	if err != nil {
		return err
	}
	for _, task := range found {
		if _, err := notifications.Dispatch(ctx, notifications.Intent{
			Recipient: task.OwnerID, Kind: tasks.NoticeTaskDue, Title: task.Title, Record: &change.Ref{Type: tasks.Record, ID: task.ID},
			Data:      map[string]any{"window": "today", "due_at": clock.Text(task.DueAt)},
			DedupeKey: "task_due_today:" + task.ID + ":" + today.Format(time.DateOnly),
		}); err != nil {
			return err
		}
	}
	return nil
}
