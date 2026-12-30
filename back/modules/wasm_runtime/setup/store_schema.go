package setup

import (
	"context"

	"aphel/clock"
	"aphel/database"
	"aphel/field"
	"aphel/fields/settings"
	"aphel/modules/wasm_runtime/manifest"
)

type ownedObject struct {
	owner    *string
	declared *struct {
		Storage string `json:"storage"`
	}
}

func objectWith(ctx context.Context, q database.Querier, key string) (*ownedObject, error) {
	return database.First(ctx, q, func(row database.Row) (found ownedObject, err error) {
		var declared database.Stored[*struct {
			Storage string `json:"storage"`
		}]
		err = row.Scan(&found.owner, &declared)
		found.declared = declared.Value
		return found, err
	}, "SELECT module_key, entity_definition FROM custom_objects WHERE `key` = ?", key)
}

func updateObject(ctx context.Context, q database.Querier, key string, entity *manifest.Entity) error {
	_, err := database.Exec(ctx, q, "UPDATE custom_objects SET label_singular = ?, label_plural = ?, description = ?, owner_enabled = ?, is_internal = ?, is_active = TRUE, "+
		"updated_at = CURRENT_TIMESTAMP(6) WHERE `key` = ?", entity.Label, entity.LabelPlural, entity.Description, entity.OwnerEnabled, entity.Internal, key)
	return err
}

func declareObject(ctx context.Context, tx *database.Tx, key, plugin string, entity *manifest.Entity) error {
	written, err := database.JSON(entity)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, tx, "UPDATE custom_objects SET entity_definition = ? WHERE `key` = ? AND module_key = ?", written, key, plugin)
	return err
}

type claim struct {
	id     string
	owner  *string
	system bool
	column *string
	kind   string
}

func (c *claim) ownedBy(plugin string) bool { return c.owner != nil && *c.owner == plugin }

func claimOf(ctx context.Context, q database.Querier, recordType, key string) (*claim, error) {
	return database.First(ctx, q, func(row database.Row) (found claim, err error) {
		return found, row.Scan(&found.id, &found.owner, &found.system, &found.column, &found.kind)
	}, "SELECT id, module_key, is_system, column_name, field_type FROM field_definitions WHERE record_type = ? AND `key` = ?", recordType, key)
}

func insertField(ctx context.Context, tx *database.Tx, plugin string, created *field.Definition) error {
	config, err := database.JSON(created.Config.JSON())
	if err != nil {
		return err
	}
	if _, err := database.Exec(ctx, tx, "INSERT INTO field_definitions (id, record_type, `key`, label, field_type, is_system, column_name, is_required, is_unique, "+
		"is_searchable, is_personal, is_sensitive, is_active, position, config, module_key) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, TRUE, ?, ?, ?)",
		created.ID, created.RecordType, created.Key, created.Label, created.TypeName(), created.System, created.ColumnName, created.Required, created.Unique,
		created.Searchable, created.Personal, created.Sensitive, created.Position, config, plugin); err != nil {
		return err
	}
	return settings.InsertOptions(ctx, tx, created.ID, created.Options)
}

func updateField(ctx context.Context, tx *database.Tx, plugin string, updated *field.Definition) error {
	config, err := database.JSON(updated.Config.JSON())
	if err != nil {
		return err
	}
	if _, err := database.Exec(ctx, tx, "UPDATE field_definitions SET module_key = ?, is_system = ?, column_name = ?, label = ?, is_required = ?, is_unique = ?, "+
		"is_searchable = ?, is_personal = ?, is_sensitive = ?, config = ?, is_active = TRUE WHERE id = ?",
		plugin, updated.System, updated.ColumnName, updated.Label, updated.Required, updated.Unique, updated.Searchable, updated.Personal, updated.Sensitive,
		config, updated.ID); err != nil {
		return err
	}
	return replaceOptions(ctx, tx, updated)
}

func replaceOptions(ctx context.Context, tx *database.Tx, updated *field.Definition) error {
	retired := database.NewStatement("UPDATE field_options SET is_active = FALSE WHERE field_id = ?", updated.ID)
	if len(updated.Options) > 0 {
		added := database.NewStatement("INSERT INTO field_options (id, field_id, value, label, color, position, is_active) VALUES ")
		values := make([]string, len(updated.Options))
		for index, option := range updated.Options {
			if index > 0 {
				added.Add(", ")
			}
			added.Add("(?, ?, ?, ?, ?, ?, TRUE)", clock.NewID(), updated.ID, option.Value, option.Label, option.Color, index)
			values[index] = option.Value
		}
		added.Add(" AS new ON DUPLICATE KEY UPDATE label = new.label, color = new.color, is_active = TRUE")
		if _, err := database.Run(ctx, tx, added); err != nil {
			return err
		}
		retired.Add(" AND value NOT IN ").AddList(values)
	}
	_, err := database.Run(ctx, tx, retired)
	return err
}

type ownedField struct{ id, recordType, key, kind string }

func fieldsOf(ctx context.Context, q database.Querier, plugin string, onlyActive bool) ([]ownedField, error) {
	return database.All(ctx, q, func(row database.Row) (found ownedField, err error) {
		return found, row.Scan(&found.id, &found.recordType, &found.key, &found.kind)
	}, "SELECT id, record_type, `key`, field_type FROM field_definitions WHERE module_key = ? AND (is_active OR NOT ?)", plugin, onlyActive)
}

func deactivateFields(ctx context.Context, tx *database.Tx, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := database.Run(ctx, tx, database.NewStatement("UPDATE field_definitions SET is_active = FALSE WHERE id IN ").AddList(ids))
	return err
}

func deactivateObjects(ctx context.Context, tx *database.Tx, plugin string, declared []string) error {
	s := database.NewStatement("UPDATE custom_objects SET is_active = FALSE WHERE module_key = ? AND is_active = TRUE", plugin)
	if len(declared) > 0 {
		s.Add(" AND `key` NOT IN ").AddList(declared)
	}
	_, err := database.Run(ctx, tx, s)
	return err
}

func setSchemaActive(ctx context.Context, tx *database.Tx, plugin string, active bool) error {
	if _, err := database.Exec(ctx, tx, "UPDATE custom_objects SET is_active = ? WHERE module_key = ?", active, plugin); err != nil {
		return err
	}
	_, err := database.Exec(ctx, tx, `UPDATE field_definitions SET is_active = ? WHERE module_key = ? AND record_type NOT LIKE 'co\_%'`, active, plugin)
	return err
}

func purgeKind(ctx context.Context, tx *database.Tx, recordType string) (attached []string, err error) {
	attached, err = database.All(ctx, tx, database.Value[string], "SELECT file_id FROM attachments WHERE record_type = ?", recordType)
	if err != nil {
		return nil, err
	}
	for _, table := range []string{"attachments", "record_shares", "custom_field_values", "custom_field_multi_values", "field_definitions"} {
		if _, err := database.Exec(ctx, tx, "DELETE FROM "+table+" WHERE record_type = ?", recordType); err != nil {
			return nil, err
		}
	}
	_, err = database.Exec(ctx, tx, "DELETE FROM role_permissions WHERE permission LIKE ?", recordType+".%")
	return attached, err
}

func deleteSchema(ctx context.Context, tx *database.Tx, plugin string) error {
	if _, err := database.Exec(ctx, tx, "DELETE FROM field_definitions WHERE module_key = ?", plugin); err != nil {
		return err
	}
	_, err := database.Exec(ctx, tx, "DELETE FROM custom_objects WHERE module_key = ?", plugin)
	return err
}

func dropTable(ctx context.Context, db *database.DB, table string) error {
	_, err := database.Exec(ctx, db, "DROP TABLE IF EXISTS "+database.Quote(table))
	return err
}
