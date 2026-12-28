package authority

import (
	"context"

	"aphel/database"
	"aphel/tenant"
)

func tokenScopes(ctx context.Context, token, user string) ([]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.First(ctx, db, func(row database.Row) (scopes database.Stored[[]string], err error) { return scopes, row.Scan(&scopes) },
		"SELECT scopes FROM api_tokens WHERE id = ? AND created_by = ? AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > UTC_TIMESTAMP(6))", token, user)
	if err != nil || found == nil {
		return nil, err
	}
	return append([]string{}, found.Value...), nil
}
