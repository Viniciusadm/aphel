package files

import (
	"context"
	"log/slog"
	"slices"
	"strings"

	"aphel/database"
	"aphel/module"
	"aphel/organization"
	"aphel/record"
	"aphel/tenant"
)

type Access int

const (
	Shared Access = iota
	ForRequester
	Restricted
)

type Reference struct {
	Table     string
	Column    string
	Generated Access
}

var ownReferences = []Reference{
	{Table: "attachments", Column: "file_id"},
	{Table: "organization_settings", Column: "logo_file_id"},
	{Table: "organization_settings", Column: "logo_dark_file_id"},
	{Table: "organization_settings", Column: "icon_file_id"},
	{Table: "organization_settings", Column: "login_image_file_id"},
	{Table: "users", Column: "avatar_file_id"},
	{Table: "installed_modules", Column: "data_export_file_id"},
}

func generatedAs(ctx context.Context, id string) (Access, error) {
	references, err := module.Extensions[Reference](ctx)
	if err != nil {
		return Shared, err
	}
	statement := database.NewStatement("SELECT GREATEST(0")
	generated := false
	for _, reference := range references {
		if reference.Generated == Shared {
			continue
		}
		generated = true
		statement.Add(", IF(EXISTS(SELECT 1 FROM "+database.Quote(reference.Table)+" WHERE "+database.Quote(reference.Column)+" = ?), ?, 0)",
			id, int(reference.Generated))
	}
	if !generated {
		return Shared, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return Shared, err
	}
	found, err := database.SelectFirst(ctx, db, database.Value[int], statement.Add(")"))
	if err != nil {
		return Shared, err
	}
	return Access(*found), nil
}

func References(ctx context.Context) ([]Reference, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	declared := slices.Clone(ownReferences)
	for _, owner := range app.Modules() {
		for _, extension := range owner.Extensions {
			reference, ok := extension.(Reference)
			if ok && record.ValidColumn(reference.Table) && record.ValidColumn(reference.Column) {
				declared = append(declared, reference)
			}
		}
	}
	return declared, nil
}

type column struct{ table, name string }

func ExistingReferences(ctx context.Context, q database.Querier) ([]Reference, error) {
	declared, err := References(ctx)
	if err != nil {
		return nil, err
	}
	var tables []string
	for _, reference := range declared {
		tables = append(tables, reference.Table)
	}
	slices.Sort(tables)
	existing, err := database.Select(ctx, q, func(row database.Row) (found column, err error) {
		return found, row.Scan(&found.table, &found.name)
	}, database.NewStatement("SELECT TABLE_NAME, COLUMN_NAME FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME IN ").
		AddList(slices.Compact(tables)))
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(declared, func(reference Reference) bool {
		return !slices.Contains(existing, column{reference.Table, reference.Column})
	}), nil
}

func Unreferenced(references []Reference, alias string) string {
	conditions := make([]string, len(references))
	for index, reference := range references {
		conditions[index] = "NOT EXISTS (SELECT 1 FROM " + database.Quote(reference.Table) + " rf WHERE rf." + database.Quote(reference.Column) + " = " + alias + ".id)"
	}
	if len(conditions) == 0 {
		return "TRUE"
	}
	return strings.Join(conditions, " AND ")
}

type orphan struct{ id, key string }

func DeleteUnreferenced(ctx context.Context, tx *database.Tx, candidates []string) error {
	if len(candidates) == 0 {
		return nil
	}
	references, err := ExistingReferences(ctx, tx)
	if err != nil {
		return err
	}
	orphans, err := database.Select(ctx, tx, func(row database.Row) (found orphan, err error) {
		return found, row.Scan(&found.id, &found.key)
	}, database.NewStatement("SELECT f.id, f.storage_key FROM files f WHERE f.id IN ").AddList(candidates).Add(" AND "+Unreferenced(references, "f")))
	if err != nil || len(orphans) == 0 {
		return err
	}
	ids, keys := make([]string, len(orphans)), make([]string, len(orphans))
	for index, found := range orphans {
		ids[index], keys[index] = found.id, found.key
	}
	if _, err := database.Run(ctx, tx, database.NewStatement("DELETE FROM files WHERE id IN ").AddList(ids)); err != nil {
		return err
	}
	tx.AfterCommit(func(ctx context.Context) { discard(ctx, keys...) })
	return nil
}

func discard(ctx context.Context, keys ...string) {
	ctx = context.WithoutCancel(ctx)
	kept, err := organization.Storage(ctx)
	if err != nil {
		slog.WarnContext(ctx, "could not remove stored files", "count", len(keys), "error", err)
		return
	}
	for _, key := range keys {
		if err := kept.Delete(ctx, key); err != nil {
			slog.WarnContext(ctx, "could not remove a stored file", "key", key, "error", err)
		}
	}
}
