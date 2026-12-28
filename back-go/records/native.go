package records

import (
	"context"
	"slices"
	"time"

	"aphel/database"
	"aphel/field"
	"aphel/fields"
	"aphel/record"
	"aphel/tenant"
)

const (
	ownerName   = "owner_display_name"
	createdBy   = "created_by"
	archivedKey = "archived_at"
)

func Own(entity *record.Entity, values record.Values) record.Values {
	own := record.Values{}
	for index := range entity.Fields {
		if known := &entity.Fields[index]; known.Writable() && !known.Contributed() && !keeps(entity, known.Key) {
			own[known.Key] = values[known.Key]
		}
	}
	return own
}

func Replace(ctx context.Context, tx *database.Tx, entity *record.Entity, before *record.Snapshot, values record.Values) error {
	return writeRow(ctx, tx, &record.Draft{Entity: entity, Record: before.Record, Mode: record.Updating, Before: before, Values: values}, nil)
}

func SoftDelete(ctx context.Context, tx *database.Tx, entity *record.Entity, id string) error {
	return deleteRow(ctx, tx, entity, id)
}

func natives(ctx context.Context, entity *record.Entity, ids []string, wanted func(*record.Field) bool, beside *reading) (map[string]record.Values, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	detailed, owned := *entity, entity.OwnerColumn != ""
	detailed.Fields = slices.DeleteFunc(slices.Clone(entity.Fields), func(known record.Field) bool { return !wanted(&known) || known.Key == createdBy })
	detailed.Fields = append(detailed.Fields, record.Field{Key: createdBy, Type: field.User})
	if owned {
		name := "SELECT u.display_name FROM users u WHERE u.id = {record}." + database.Quote(entity.OwnerColumn)
		detailed.Fields = append(detailed.Fields, record.Field{Key: ownerName, Type: field.Text, Computed: name})
	}
	if entity.ArchivedColumn != "" {
		detailed.Fields = append(detailed.Fields, record.Field{Key: archivedKey, Column: entity.ArchivedColumn, Type: field.DateTime})
	}
	found, err := completeValues(ctx, db, &detailed, ids, every, "", beside)
	if err != nil {
		return nil, err
	}
	for id, item := range found {
		if item["id"] = id; owned {
			item["owner"] = ownerOf(entity, item)
			delete(item, ownerName)
		}
		if item[versionField], err = wholeSeconds(item[versionField]); err != nil {
			return nil, err
		}
	}
	return found, nil
}

func ownerOf(entity *record.Entity, item record.Values) any {
	name, named := item[ownerName].(string)
	if !named {
		return nil
	}
	return record.Values{"id": item[entity.OwnerKey()], "display_name": name}
}

func Identities(ctx context.Context, entity *record.Entity, ids []string) (map[string]record.Values, error) {
	return natives(ctx, entity, ids, func(known *record.Field) bool { return known.Key == entity.Title || known.Key == entity.OwnerKey() }, nil)
}

func Columns(ctx context.Context, entity *record.Entity, ids []string, keys ...string) (map[string]record.Values, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return systemValues(ctx, db, entity, ids, func(known *record.Field) bool { return slices.Contains(keys, known.Key) }, "")
}

func Details(ctx context.Context, entity *record.Entity, ids []string) ([]record.Values, error) {
	return details(ctx, entity, ids, nil)
}

func DetailsBeside(ctx context.Context, entity *record.Entity, ids []string) ([]record.Values, map[string]any, error) {
	beside := besideOf(entity)
	items, err := details(ctx, entity, ids, beside)
	return items, beside.found, err
}

func details(ctx context.Context, entity *record.Entity, ids []string, beside *reading) ([]record.Values, error) {
	found, err := natives(ctx, entity, ids, every, beside)
	if err != nil {
		return nil, err
	}
	custom, err := visibleCustom(ctx, entity, ids)
	if err != nil {
		return nil, err
	}
	items := make([]record.Values, 0, len(ids))
	for _, id := range ids {
		item := found[id]
		if item == nil {
			continue
		}
		if item[fields.CustomPrefix] = custom[id]; custom[id] == nil {
			item[fields.CustomPrefix] = record.Values{}
		}
		items = append(items, item)
	}
	return items, nil
}

func visibleCustom(ctx context.Context, entity *record.Entity, ids []string) (map[string]record.Values, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	set, err := fields.Visible(ctx, entity)
	if err != nil {
		return nil, err
	}
	return set.Values(ctx, db, ids)
}

func wholeSeconds(value any) (any, error) {
	written, ok := value.(string)
	if !ok {
		return value, nil
	}
	moment, err := time.Parse(time.RFC3339Nano, written)
	return moment.UTC().Format("2006-01-02T15:04:05Z"), err
}
