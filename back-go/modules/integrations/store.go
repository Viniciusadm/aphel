package integrations

import (
	"context"
	"time"

	"aphel/database"
	"aphel/system"
	"aphel/tenant"
)

func failures(ctx context.Context, since time.Time, limit int) ([]system.Failure, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, func(row database.Row) (system.Failure, error) {
		var id, provider string
		var problem *string
		var occurred time.Time
		err := row.Scan(&id, &provider, &problem, &occurred)
		return system.NewFailure(system.Integration, id, provider, problem, nil, occurred), err
	}, "SELECT id, provider_key, last_error, last_error_at FROM integrations WHERE status = 'error' AND last_error_at IS NOT NULL AND last_error_at >= ? ORDER BY last_error_at DESC LIMIT ?", since, limit)
}
