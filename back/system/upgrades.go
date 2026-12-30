package system

import (
	"context"
	"time"

	"aphel/clock"
	"aphel/database"
)

type Upgrade struct {
	FromVersion   *string
	ToVersion     string
	FromMigration *int64
	ToMigration   *int64
	Applied       []string
	Problem       *string
	StartedAt     time.Time
}

func upgradesKept(ctx context.Context, db *database.DB) (bool, error) {
	found, err := database.First(ctx, db, database.Value[int],
		"SELECT 1 FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = 'system_upgrades'")
	return found != nil, err
}

func LastUpgrade(ctx context.Context, db *database.DB) (*string, error) {
	if kept, err := upgradesKept(ctx, db); err != nil || !kept {
		return nil, err
	}
	return database.First(ctx, db, database.Value[string],
		"SELECT to_version FROM system_upgrades WHERE status = 'succeeded' ORDER BY started_at DESC LIMIT 1")
}

func (u *Upgrade) Record(ctx context.Context, db *database.DB) (bool, error) {
	kept, err := upgradesKept(ctx, db)
	if err != nil || !kept {
		return false, err
	}
	applied, err := database.JSON(u.Applied)
	if err != nil {
		return false, err
	}
	status := "succeeded"
	if u.Problem != nil {
		status = "failed"
	}
	_, err = database.Exec(ctx, db, "INSERT INTO system_upgrades (id, from_version, to_version, from_migration, to_migration, status,"+
		" applied_migrations, error, hostname, backup_confirmed, started_at, finished_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, TRUE, ?, ?)",
		clock.NewID(), u.FromVersion, u.ToVersion, u.FromMigration, u.ToMigration, status, applied, u.Problem, Hostname(), u.StartedAt, clock.Now())
	return err == nil, err
}
