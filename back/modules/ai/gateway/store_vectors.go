package gateway

import (
	"context"

	"aphel/contracts/ai"
	"aphel/database"
	"aphel/tenant"
)

func storedItems(ctx context.Context, q database.Querier, collection, group string) ([]storedVector, error) {
	return database.All(ctx, q, func(row database.Row) (found storedVector, err error) {
		return found, row.Scan(&found.Item, &found.Model, &found.Hash)
	}, "SELECT item_id, model, text_hash FROM ai_embeddings WHERE collection = ? AND group_id = ?", collection, group)
}

func forgetOthers(ctx context.Context, tx *database.Tx, collection, group string, kept []*vector) error {
	names := make([]string, len(kept))
	for index := range kept {
		names[index] = kept[index].item
	}
	_, err := database.Exec(ctx, tx, "DELETE FROM ai_embeddings WHERE collection = ? AND group_id = ? AND item_id NOT IN ("+database.Marks(len(names))+")",
		append([]any{collection, group}, database.Arguments(names)...)...)
	return err
}

func saveVector(ctx context.Context, tx *database.Tx, collection, group, model string, item *vector) error {
	_, err := database.Exec(ctx, tx, `INSERT INTO ai_embeddings (collection, group_id, item_id, model, text_hash, dimensions, vector, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP(6))
		ON DUPLICATE KEY UPDATE model = VALUES(model), text_hash = VALUES(text_hash), dimensions = VALUES(dimensions), vector = VALUES(vector), updated_at = VALUES(updated_at)`,
		collection, group, item.item, model, item.hash, len(item.value), packed(item.value))
	return err
}

func removeVectors(ctx context.Context, collection, group string) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "DELETE FROM ai_embeddings WHERE collection = ? AND group_id = ?", collection, group)
	return err
}

func vectorsIn(ctx context.Context, query *ai.VectorQuery, model string) ([]storedMatch, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	wanted := database.NewStatement("SELECT group_id, item_id, vector FROM ai_embeddings WHERE collection = ? AND model = ?", query.Collection, model)
	if len(query.Groups) > 0 {
		wanted.Add(" AND group_id IN ("+database.Marks(len(query.Groups))+")", database.Arguments(query.Groups)...)
	}
	return database.Select(ctx, db, func(row database.Row) (found storedMatch, err error) {
		return found, row.Scan(&found.Group, &found.Item, &found.Value)
	}, wanted)
}
