package jobs

import (
	"cmp"
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"aphel/clock"
	"aphel/database"
	"aphel/tenant"
)

type Schedule struct {
	Kind        string
	Cron        string
	Payload     any
	Queue       string
	MaxAttempts int
}

type scheduled struct {
	id, kind, cron, queue string
	payload               json.RawMessage
	attempts              int
	due                   time.Time
}

func Ensure(ctx context.Context, schedules []Schedule) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	now := clock.Now()
	for _, schedule := range schedules {
		cron, err := ParseCron(schedule.Cron)
		if err != nil {
			return err
		}
		next, _ := cron.Next(now)
		if schedule.Payload == nil {
			schedule.Payload = struct{}{}
		}
		payload, err := database.JSON(schedule.Payload)
		if err != nil {
			return err
		}
		_, err = database.Exec(ctx, db, "INSERT INTO scheduled_jobs (id, kind, cron, payload, queue, max_attempts, next_run_at) VALUES (?, ?, ?, ?, ?, ?, ?) AS incoming "+
			"ON DUPLICATE KEY UPDATE next_run_at = IF(scheduled_jobs.cron = incoming.cron, scheduled_jobs.next_run_at, incoming.next_run_at), "+
			"cron = incoming.cron, payload = incoming.payload, queue = incoming.queue, max_attempts = incoming.max_attempts",
			clock.NewID(), schedule.Kind, cron.String(), payload, cmp.Or(schedule.Queue, defaultQueue), cmp.Or(schedule.MaxAttempts, defaultAttempts), next)
		if err != nil {
			return err
		}
	}
	return nil
}

func tick(ctx context.Context, allowed func(context.Context, string) bool) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	now := clock.Now()
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		due, err := database.All(ctx, tx, func(row database.Row) (found scheduled, err error) {
			return found, row.Scan(&found.id, &found.kind, &found.cron, &found.payload, &found.queue, &found.attempts, &found.due)
		}, "SELECT id, kind, cron, payload, queue, max_attempts, next_run_at FROM scheduled_jobs WHERE enabled = 1 AND next_run_at <= ? ORDER BY next_run_at FOR UPDATE SKIP LOCKED", now)
		if err != nil {
			return err
		}
		for _, job := range due {
			if err := job.release(ctx, tx, now, allowed(ctx, job.kind)); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s scheduled) release(ctx context.Context, tx *database.Tx, now time.Time, allowed bool) error {
	cron, err := ParseCron(s.cron)
	var next time.Time
	var fires bool
	if err == nil {
		next, fires = cron.Next(now)
	}
	if !fires {
		slog.WarnContext(ctx, "disabling a scheduled job with an invalid cron expression", "kind", s.kind, "cron", s.cron)
		_, err := database.Exec(ctx, tx, "UPDATE scheduled_jobs SET enabled = 0 WHERE id = ?", s.id)
		return err
	}
	if !allowed {
		_, err := database.Exec(ctx, tx, "UPDATE scheduled_jobs SET next_run_at = ? WHERE id = ?", next, s.id)
		return err
	}
	_, err = Enqueue(ctx, tx, Job{
		Queue: s.queue, Kind: s.kind, Payload: s.payload, MaxAttempts: s.attempts,
		UniqueKey: "scheduled:" + s.kind + ":" + s.due.UTC().Format("2006-01-02T15:04:05.000000Z"),
	})
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, tx, "UPDATE scheduled_jobs SET last_run_at = ?, next_run_at = ? WHERE id = ?", now, next, s.id)
	return err
}
