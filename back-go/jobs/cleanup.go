package jobs

import (
	"context"
	"time"

	"aphel/database"
	"aphel/tenant"
)

const (
	CleanupKind  = "jobs.cleanup"
	cleanupBatch = 5000
	keepFinished = 24 * time.Hour
	keepFailed   = 30 * 24 * time.Hour
)

var CleanupSchedule = Schedule{Kind: CleanupKind, Cron: "0 17 * * * *", MaxAttempts: 1}

func Cleanup(ctx context.Context, _ Reserved) error {
	for column, kept := range map[string]time.Duration{"finished_at": keepFinished, "failed_at": keepFailed} {
		if err := Purge(ctx, "DELETE FROM jobs WHERE "+column+" < UTC_TIMESTAMP(6) - INTERVAL ? SECOND LIMIT ?", int64(kept/time.Second)); err != nil {
			return err
		}
	}
	return nil
}

func Purge(ctx context.Context, statement string, arguments ...any) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	for {
		deleted, err := database.Exec(ctx, db, statement, append(arguments, cleanupBatch)...)
		if err != nil || deleted < cleanupBatch {
			return err
		}
	}
}
