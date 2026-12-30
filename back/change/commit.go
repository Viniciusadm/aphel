package change

import (
	"context"

	"aphel/database"
	"aphel/tenant"
)

func Commit(ctx context.Context, mutation Mutation, write func(context.Context, *database.Tx) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := write(ctx, tx); err != nil {
			return err
		}
		return Record(ctx, tx, mutation)
	})
}
