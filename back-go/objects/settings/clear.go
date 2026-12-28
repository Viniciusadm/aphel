package settings

import (
	"context"

	"aphel/database"
	"aphel/fields"
	"aphel/module"
	"aphel/query"
)

type TypedTable string

func clearType(ctx context.Context, tx *database.Tx, kind string) error {
	declared, err := module.AllExtensions[TypedTable](ctx)
	if err != nil {
		return err
	}
	sets, err := module.Extensions[*query.ReferenceSet](ctx)
	if err != nil {
		return err
	}
	for _, known := range sets {
		declared = append(declared, TypedTable(known.Links))
	}
	declared = append(declared, "custom_field_multi_values", "custom_field_values", "field_permissions", "field_permission_versions", "field_definitions")
	cleared := map[TypedTable]bool{}
	for _, name := range declared {
		if cleared[name] {
			continue
		}
		cleared[name] = true
		if _, err := database.Exec(ctx, tx, "DELETE FROM "+database.Quote(string(name))+" WHERE record_type = ?", kind); err != nil {
			return err
		}
	}
	tx.AfterCommit(fields.Changed)
	_, err = database.Exec(ctx, tx, "DELETE FROM role_permissions WHERE permission LIKE ?", kind+".%")
	return err
}
