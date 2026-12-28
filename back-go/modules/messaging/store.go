package messaging

import (
	"context"

	"aphel/database"
	"aphel/tenant"
)

func transact(ctx context.Context, work func(ctx context.Context, tx *database.Tx) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, work)
}

func one[T any](ctx context.Context, scan func(database.Row) (T, error), statement string, arguments ...any) (found T, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return found, err
	}
	stored, err := database.First(ctx, db, scan, statement, arguments...)
	if err != nil || stored == nil {
		return found, err
	}
	return *stored, nil
}

func many[T any](ctx context.Context, scan func(database.Row) (T, error), statement *database.Statement) ([]T, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.Select(ctx, db, scan, statement)
}

func apply(ctx context.Context, statement string, arguments ...any) (int64, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	return database.Exec(ctx, db, statement, arguments...)
}
