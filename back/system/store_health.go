package system

import (
	"context"
	"time"

	"aphel/database"
)

func ping(ctx context.Context, db *database.DB) error {
	_, err := database.First(ctx, db, database.Value[int], "SELECT 1")
	return err
}

func moment(ctx context.Context, db *database.DB, statement string, arguments ...any) (*time.Time, error) {
	found, err := database.First(ctx, db, database.Value[*time.Time], statement, arguments...)
	if err != nil || found == nil {
		return nil, err
	}
	return *found, nil
}

func oldestReadyJob(ctx context.Context, db *database.DB, now time.Time) (*time.Time, error) {
	return moment(ctx, db, "SELECT MIN(run_at) FROM jobs WHERE finished_at IS NULL AND failed_at IS NULL AND locked_at IS NULL AND run_at <= ?", now)
}

func OldestSchedule(ctx context.Context, db *database.DB) (*time.Time, error) {
	return moment(ctx, db, "SELECT MIN(next_run_at) FROM scheduled_jobs WHERE enabled = 1")
}

func LastBeat(ctx context.Context, db *database.DB, host *string) (*time.Time, error) {
	return moment(ctx, db, "SELECT MAX(last_seen_at) FROM system_heartbeats WHERE role = ? AND (? IS NULL OR hostname = ?)", WorkerRole, host, host)
}
