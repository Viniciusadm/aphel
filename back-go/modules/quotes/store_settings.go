package quotes

import (
	"aphel/database"
	"aphel/records"
	"aphel/tenant"
	"context"
)

func readSettings(ctx context.Context) (*settings, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.First(ctx, db, func(row database.Row) (known settings, err error) {
		var stages database.Stored[map[string]string]
		err = row.Scan(&known.ValidDays, &known.Terms, &stages, &known.UpdatedAt)
		known.Stages = stages.Value
		return known, err
	}, "SELECT default_valid_days, default_terms, accept_stages, updated_at FROM quote_settings WHERE id = 1")
	if err != nil {
		return nil, err
	}
	if found == nil {
		found = &settings{}
	}
	if found.Stages == nil {
		found.Stages = map[string]string{}
	}
	return found, nil
}

func (s *settings) save(ctx context.Context, tx *database.Tx) error {
	stages, err := database.JSON(s.Stages)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, tx, "INSERT INTO quote_settings (id, default_valid_days, default_terms, accept_stages, updated_by, updated_at) VALUES (1, ?, ?, ?, ?, ?) "+
		"ON DUPLICATE KEY UPDATE default_valid_days = VALUES(default_valid_days), default_terms = VALUES(default_terms), accept_stages = VALUES(accept_stages), "+
		"updated_by = VALUES(updated_by), updated_at = VALUES(updated_at)", s.ValidDays, s.Terms, stages, records.Creator(ctx), s.UpdatedAt)
	return err
}
