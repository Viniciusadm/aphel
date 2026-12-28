package records

import (
	"cmp"
	"context"
	"slices"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/record"
)

func sortChanges(changes []change.Field) {
	slices.SortFunc(changes, func(left, right change.Field) int { return cmp.Compare(left.Field, right.Field) })
}

func archivedAt(ctx context.Context, q database.Querier, entity *record.Entity, id string) (*time.Time, error) {
	found, err := database.First(ctx, q, database.Value[*time.Time],
		"SELECT "+database.Quote(entity.ArchivedColumn)+" FROM "+database.Quote(entity.Table)+" WHERE id = ?", id)
	if err != nil || found == nil {
		return nil, err
	}
	return *found, nil
}

func setArchived(ctx context.Context, tx *database.Tx, entity *record.Entity, id string, archived bool) (*time.Time, error) {
	now := clock.Now()
	var moment *time.Time
	if archived {
		moment = &now
	}
	_, err := database.Exec(ctx, tx, "UPDATE "+database.Quote(entity.Table)+" SET "+database.Quote(entity.ArchivedColumn)+
		" = ?, updated_at = ? WHERE id = ?", moment, now, id)
	return moment, err
}
