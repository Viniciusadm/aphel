package favorites

import (
	"context"
	"time"

	"aphel/contracts/favorites"
	"aphel/database"
	"aphel/tenant"
)

const selected = "SELECT id, favorite_type, record_type, target_id, position, created_at FROM favorites WHERE user_id = ? ORDER BY position, created_at, id"

type stored struct {
	target
	id        string
	position  int
	createdAt time.Time
}

func scan(row database.Row) (found stored, err error) {
	return found, row.Scan(&found.id, &found.kind, &found.recordType, &found.target.id, &found.position, &found.createdAt)
}

func findAll(ctx context.Context, userID string) ([]stored, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, scan, selected, userID)
}

func lockAll(ctx context.Context, tx *database.Tx, userID string) ([]stored, error) {
	if _, err := database.First(ctx, tx, database.Value[string], "SELECT id FROM users WHERE id = ? FOR UPDATE", userID); err != nil {
		return nil, err
	}
	return database.All(ctx, tx, scan, selected, userID)
}

func insert(ctx context.Context, tx *database.Tx, userID string, favorite *stored) error {
	var recordID, viewID *string
	if favorite.kind == favorites.Record {
		recordID = &favorite.target.id
	} else {
		viewID = &favorite.target.id
	}
	_, err := database.Exec(ctx, tx, "INSERT INTO favorites (id, user_id, favorite_type, record_type, record_id, view_id, target_id, position, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
		favorite.id, userID, favorite.kind, favorite.recordType, recordID, viewID, favorite.target.id, favorite.position, favorite.createdAt)
	if database.Duplicated(err) {
		return alreadyThere()
	}
	return err
}

func deleteOne(ctx context.Context, userID, id string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	removed, err := database.Exec(ctx, db, "DELETE FROM favorites WHERE user_id = ? AND id = ?", userID, id)
	return removed > 0, err
}

func savePositions(ctx context.Context, userID string, ordered []string) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	statement := database.NewStatement("UPDATE favorites SET position = CASE id")
	for position, id := range ordered {
		statement.Add(" WHEN ? THEN ?", id, position)
	}
	_, err = database.Run(ctx, db, statement.Add(" ELSE position END WHERE user_id = ?", userID))
	return err
}
