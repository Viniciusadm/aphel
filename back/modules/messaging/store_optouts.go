package messaging

import (
	"context"

	"aphel/database"
)

const optOutColumns = "SELECT id, address, scope, reason, source, created_by, created_at FROM communication_opt_outs"

func scanOptOut(row database.Row) (*OptOut, error) {
	found := new(OptOut)
	return found, row.Scan(&found.ID, &found.Address, &found.Scope, &found.Reason, &found.Source, &found.CreatedBy, &found.CreatedAt)
}

func optOutsOf(ctx context.Context, addresses []string) ([]*OptOut, error) {
	return many(ctx, scanOptOut, database.NewStatement(optOutColumns+" WHERE address IN ").AddList(addresses))
}

func storedOptOut(ctx context.Context, id string) (*OptOut, error) {
	return one(ctx, scanOptOut, optOutColumns+" WHERE id = ?", id)
}

func storedOptOuts(ctx context.Context, search string, offset, limit int) ([]*OptOut, int, error) {
	matching := func(columns string) *database.Statement {
		statement := database.NewStatement(columns)
		if search != "" {
			statement.Add(" WHERE ").AddLike("address", search)
		}
		return statement
	}
	totals, err := many(ctx, database.Value[int], matching("SELECT COUNT(*) FROM communication_opt_outs"))
	if err != nil {
		return nil, 0, err
	}
	found, err := many(ctx, scanOptOut, matching(optOutColumns).Add(" ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?", limit, offset))
	return found, totals[0], err
}

func insertOptOut(ctx context.Context, tx *database.Tx, added *OptOut) error {
	_, err := database.Exec(ctx, tx, "INSERT INTO communication_opt_outs (id, address, scope, reason, source, created_by, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
		added.ID, added.Address, added.Scope, added.Reason, added.Source, added.CreatedBy, added.CreatedAt)
	return err
}

func deleteOptOut(ctx context.Context, tx *database.Tx, id string) error {
	_, err := database.Exec(ctx, tx, "DELETE FROM communication_opt_outs WHERE id = ?", id)
	return err
}
