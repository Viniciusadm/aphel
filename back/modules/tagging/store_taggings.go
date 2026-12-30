package tagging

import (
	"context"

	"aphel/change"
	"aphel/database"
	"aphel/tenant"
)

func tagsByID(ctx context.Context, q database.Querier, ids []string) (map[string]*Tag, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	arguments := make([]any, len(ids))
	for index, id := range ids {
		arguments[index] = id
	}
	stored, err := tags.Table.Select(ctx, q, "WHERE id IN ("+database.Marks(len(ids))+")", arguments...)
	found := make(map[string]*Tag, len(stored))
	for index := range stored {
		found[stored[index].ID] = &stored[index]
	}
	return found, err
}

func findSlug(ctx context.Context, vocabularyID, slug string) (*Tag, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return tags.Table.First(ctx, db, "WHERE vocabulary_id = ? AND slug = ?", vocabularyID, slug)
}

func tagsBelow(ctx context.Context, root string) ([]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, database.Value[string],
		"WITH RECURSIVE below (id) AS (SELECT id FROM tags WHERE parent_id = ? UNION SELECT t.id FROM tags t JOIN below b ON t.parent_id = b.id) SELECT id FROM below WHERE id <> ?", root, root)
}

func recordsTagged(ctx context.Context, tagID string) ([]change.Ref, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, func(row database.Row) (found change.Ref, err error) {
		return found, row.Scan(&found.Type, &found.ID)
	}, "SELECT record_type, record_id FROM taggings WHERE tag_id = ? ORDER BY record_type, record_id", tagID)
}

func removeRecordTaggings(ctx context.Context, tx *database.Tx, subject change.Ref) error {
	_, err := database.Exec(ctx, tx, "DELETE FROM taggings WHERE record_type = ? AND record_id = ?", subject.Type, subject.ID)
	return err
}

func moveTaggings(ctx context.Context, tx *database.Tx, from change.Ref, to string) (int64, error) {
	moved, err := database.Exec(ctx, tx, "UPDATE IGNORE taggings SET record_id = ? WHERE record_type = ? AND record_id = ?", to, from.Type, from.ID)
	if err != nil {
		return 0, err
	}
	return moved, removeRecordTaggings(ctx, tx, from)
}
