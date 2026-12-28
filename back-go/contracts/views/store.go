package views

import (
	"context"

	"aphel/access"
	"aphel/database"
	"aphel/tenant"
)

func Restrict(statement *database.Statement, scope *access.Scope) *database.Statement {
	statement.Add(" AND (visibility = 'organization' OR owner_id = ?", scope.UserID)
	if len(scope.TeamIDs) > 0 {
		statement.Add(" OR (visibility = 'team' AND team_id IN (").AddList(scope.TeamIDs).Add("))")
	}
	return statement.Add(")")
}

func teamExists(ctx context.Context, id string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	return database.Exists(ctx, db, "SELECT 1 FROM teams WHERE id = ?", id)
}
