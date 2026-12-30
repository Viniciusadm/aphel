package files

import (
	"context"

	"aphel/change"
	"aphel/database"
	"aphel/tenant"
)

type Step func(ctx context.Context, tx *database.Tx) error

func Settle(ctx context.Context, generated *File, save Step, mutation change.Mutation) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if generated != nil {
			if err := Register(ctx, tx, generated); err != nil {
				return err
			}
		}
		if err := save(ctx, tx); err != nil {
			return err
		}
		return change.Record(ctx, tx, mutation)
	})
}

func Retire(ctx context.Context, id *string, erase Step, mutation change.Mutation) error {
	var generated *File
	if id != nil {
		var err error
		if generated, err = Find(ctx, *id); err != nil {
			return err
		}
	}
	err := Settle(ctx, nil, func(ctx context.Context, tx *database.Tx) error {
		if err := erase(ctx, tx); err != nil || id == nil {
			return err
		}
		_, err := database.Exec(ctx, tx, "DELETE FROM files WHERE id = ?", *id)
		return err
	}, mutation)
	if err == nil && generated != nil {
		Discard(ctx, generated)
	}
	return err
}
