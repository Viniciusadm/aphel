package tasks

import (
	"context"

	"aphel/database"
)

func findTypes(ctx context.Context, q database.Querier, withInactive bool) ([]activityType, error) {
	return activityTypes.Select(ctx, q, "WHERE (is_active OR ?) ORDER BY position, name, id", withInactive)
}

func saveTypeOrder(ctx context.Context, tx *database.Tx, ids []string) error {
	statement := database.NewStatement("UPDATE task_types SET position = CASE id")
	for position, id := range ids {
		statement.Add(" WHEN ? THEN ?", id, position)
	}
	_, err := database.Run(ctx, tx, statement.Add(" ELSE position END"))
	return err
}
