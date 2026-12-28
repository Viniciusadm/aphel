package leads

import (
	"context"

	"aphel/access"
	"aphel/database"
	"aphel/tenant"
)

const manage = access.Permission("lifecycle.manage")

func transaction(ctx context.Context, work func(context.Context, *database.Tx) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, work)
}
