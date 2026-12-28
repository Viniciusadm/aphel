package forecast

import (
	"context"

	"aphel/access"
	"aphel/database"
	"aphel/table"
	"aphel/tenant"
)

var settings = table.New[Settings]("forecast_settings")

func savedSettings(ctx context.Context) (*Settings, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return settings.First(ctx, db, "")
}

func write(ctx context.Context, tx *database.Tx, next *Settings) error {
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, tx, `INSERT INTO forecast_settings (id, method, categories_enabled, best_case_min_probability,
commit_min_probability, horizon_months, updated_by, created_at, updated_at) VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?)
ON DUPLICATE KEY UPDATE method = VALUES(method), categories_enabled = VALUES(categories_enabled),
best_case_min_probability = VALUES(best_case_min_probability), commit_min_probability = VALUES(commit_min_probability),
horizon_months = VALUES(horizon_months), updated_by = VALUES(updated_by), updated_at = VALUES(updated_at)`,
		string(next.Method), next.Categories, next.BestCase, next.Commit, next.Horizon, scope.UserID, *next.UpdatedAt, *next.UpdatedAt)
	return err
}
