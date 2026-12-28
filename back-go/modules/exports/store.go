package exports

import (
	"context"

	"aphel/access"
	"aphel/contracts/exports"
	"aphel/database"
	"aphel/fields"
	"aphel/httpapi"
	"aphel/record"
	"aphel/table"
	"aphel/tenant"
)

var rows = table.New[stored]("export_jobs")

func find(ctx context.Context, id string) (*stored, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return rows.Find(ctx, db, id)
}

func list(ctx context.Context, page httpapi.Page) ([]exports.Job, int, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, 0, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	total, err := database.First(ctx, db, database.Value[int], "SELECT COUNT(*) FROM export_jobs WHERE requested_by = ?", scope.UserID)
	if err != nil || total == nil || *total == 0 {
		return nil, 0, err
	}
	found, err := rows.Select(ctx, db, "WHERE requested_by = ? ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?", scope.UserID, page.Size, page.Offset())
	shown := make([]exports.Job, len(found))
	for index := range found {
		shown[index] = found[index].shown()
	}
	return shown, *total, err
}

func (s *stored) erase(ctx context.Context, tx *database.Tx) error {
	if err := rows.Delete(ctx, tx, s); err != nil || s.FileID == nil {
		return err
	}
	_, err := database.Exec(ctx, tx, "DELETE FROM files WHERE id = ?", *s.FileID)
	return err
}

func valuesOf(ctx context.Context, set *fields.Set, columns []column, ids []string) (map[string]record.Values, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	entity, statement := set.Entity, database.NewStatement("SELECT r.id")
	var keys []string
	custom := false
	for _, chosen := range columns {
		known := set.Active(chosen.key)
		if known == nil {
			continue
		}
		if custom = custom || known.Custom(); known.Custom() {
			continue
		}
		statement.Add(", CAST(" + known.System.Expression("r") + " AS CHAR)")
		keys = append(keys, chosen.key)
	}
	statement.Add(" FROM " + database.Quote(entity.Table) + " r WHERE 1 = 1")
	entity.Parted(statement, "r")
	if entity.DeletedColumn != "" {
		statement.Add(" AND " + database.Column("r", entity.DeletedColumn) + " IS NULL")
	}
	found := make(map[string]record.Values, len(ids))
	_, err = database.Select(ctx, db, func(row database.Row) (id string, err error) {
		texts, targets := make([]*string, len(keys)), make([]any, len(keys)+1)
		targets[0] = &id
		for index := range texts {
			targets[index+1] = &texts[index]
		}
		if err := row.Scan(targets...); err != nil {
			return id, err
		}
		values := make(record.Values, len(keys))
		for index, key := range keys {
			if texts[index] != nil {
				values[key] = *texts[index]
			}
		}
		found[id] = values
		return id, nil
	}, statement.Add(" AND r.id IN ").AddList(ids))
	if err != nil || !custom {
		return found, err
	}
	extra, err := set.Values(ctx, db, ids)
	for id, values := range found {
		for key, value := range extra[id] {
			values[key] = value
		}
	}
	return found, err
}

func named(ctx context.Context, statement string, ids []string) (map[string]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found := map[string]string{}
	_, err = database.Select(ctx, db, func(row database.Row) (id string, err error) {
		var label string
		err = row.Scan(&id, &label)
		found[id] = label
		return id, err
	}, database.NewStatement(statement).AddList(ids))
	return found, err
}

func emails(ctx context.Context, _ string, ids []string) (map[string]string, error) {
	return named(ctx, "SELECT id, email FROM users WHERE id IN ", ids)
}

func teamNames(ctx context.Context, _ string, ids []string) (map[string]string, error) {
	return named(ctx, "SELECT id, name FROM teams WHERE id IN ", ids)
}
