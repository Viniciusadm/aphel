package records

import (
	"context"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/query"
	"aphel/record"
)

func Delete(ctx context.Context, entity *record.Entity, id string) error {
	return inTransaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		return DeleteIn(ctx, tx, entity, id)
	})
}

func unpermitted(ctx context.Context, tx *database.Tx, entity *record.Entity, id string, refused error) error {
	if _, native := entity.Handler.(*Kind); native || !fault.Forbids(refused) {
		return refused
	}
	kind, err := kindOf(entity)
	if err != nil {
		return refused
	}
	known, valid := clock.ParseID(id)
	if !valid {
		return kind.missing()
	}
	if visible, err := query.Visible(ctx, tx, entity, known); err != nil || visible {
		return refused
	}
	return kind.missing()
}

func DeleteIn(ctx context.Context, tx *database.Tx, entity *record.Entity, id string) error {
	kind, err := kindOf(entity)
	if err != nil {
		return err
	}
	if entity.Delete == "" {
		return Unsupported(entity, "generic deletion")
	}
	if _, err := allowed(ctx, entity, entity.Delete); err != nil {
		return unpermitted(ctx, tx, entity, id, err)
	}
	before, err := changeable(ctx, tx, kind, entity, entity.Delete, id)
	if err != nil {
		return err
	}
	return discard(ctx, tx, kind, entity, before)
}

func Discard(ctx context.Context, tx *database.Tx, entity *record.Entity, id string) error {
	kind, err := kindOf(entity)
	if err != nil {
		return err
	}
	before, err := Locked(ctx, tx, entity, id)
	if err != nil || before == nil {
		return err
	}
	return discard(ctx, tx, kind, entity, before)
}

func discard(ctx context.Context, tx *database.Tx, kind *Kind, entity *record.Entity, before *record.Snapshot) error {
	subject := before.Record
	if err := Deleting(ctx, tx, entity, subject, before); err != nil {
		return err
	}
	if err := deleteRow(ctx, tx, entity, subject.ID); err != nil {
		return err
	}
	if err := Deleted(ctx, tx, entity, subject); err != nil {
		return err
	}
	if entity.DeletedColumn == "" {
		if err := Purged(ctx, tx, entity, subject); err != nil {
			return err
		}
	}
	write := &record.Write{Entity: entity, Record: subject, Mode: record.Updating, Changes: removal(entity, before.Values), Values: before.Values, Extra: before.Beside}
	if kind.Removed != nil {
		if err := kind.Removed(ctx, tx, write); err != nil {
			return err
		}
	}
	return Announce(ctx, tx, kind, deletedVerb, write)
}

func removal(entity *record.Entity, before record.Values) []change.Field {
	changes := Between(entity, before, nil)
	if !entity.Generic {
		return changes
	}
	for _, name := range unaudited {
		if before[name] != nil {
			changes = append(changes, change.Field{Field: name, Old: before[name]})
		}
	}
	sortChanges(changes)
	return changes
}

func SetArchived(ctx context.Context, entity *record.Entity, id string, archived bool) error {
	return inTransaction(ctx, func(ctx context.Context, tx *database.Tx) error { return ArchiveIn(ctx, tx, entity, id, archived) })
}

func ArchiveIn(ctx context.Context, tx *database.Tx, entity *record.Entity, id string, archived bool) error {
	kind, err := kindOf(entity)
	if err != nil {
		return err
	}
	permission := entity.Action("archive")
	if entity.ArchivedColumn == "" || permission == "" {
		return Unsupported(entity, "archive")
	}
	if _, err := allowed(ctx, entity, permission); err != nil {
		return err
	}
	before, err := changeableBeside(ctx, tx, kind, entity, permission, id, archivedBeside(entity))
	if err != nil {
		return err
	}
	previous := *before.Beside.(**time.Time)
	if (previous != nil) == archived {
		return nil
	}
	subject := before.Record
	if archived {
		if err := Archiving(ctx, tx, entity, subject); err != nil {
			return err
		}
	}
	moment, err := setArchived(ctx, tx, entity, subject.ID, archived)
	if err != nil {
		return err
	}
	verb := archivedVerb
	if !archived {
		verb = unarchivedVerb
		if err := Restored(ctx, tx, entity, subject); err != nil {
			return err
		}
	}
	changed := change.Field{Field: "archived_at", Old: kind.moment(previous), New: kind.moment(moment)}
	return Announce(ctx, tx, kind, verb, &record.Write{Entity: entity, Record: subject, Mode: record.Updating, Changes: []change.Field{changed}, Values: before.Values})
}
