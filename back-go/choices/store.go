package choices

import (
	"context"
	"time"

	"aphel/database"
	"aphel/tenant"
)

func (l *List) Listed(ctx context.Context, inactive bool) ([]Choice, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	const inOrder = "ORDER BY position, created_at"
	if inactive {
		return l.Table.Select(ctx, db, inOrder)
	}
	return l.Table.Select(ctx, db, "WHERE is_active = TRUE "+inOrder)
}

func (l *List) ByID(ctx context.Context, id string) (*Choice, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return l.Table.Find(ctx, db, id)
}

func (l *List) place(ctx context.Context, tx *database.Tx, ids []string, at time.Time) error {
	positions := database.NewStatement("UPDATE " + database.Quote(l.Table.Name()) + " SET position = CASE id")
	for position, id := range ids {
		positions.Add(" WHEN ? THEN ?", id, position)
	}
	_, err := database.Run(ctx, tx, positions.Add(" ELSE position END, updated_at = ? WHERE id IN ", at).AddList(ids))
	return err
}
