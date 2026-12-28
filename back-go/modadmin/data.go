package modadmin

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"

	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/secrets"
	"aphel/tenant"
)

const mostPurgePasses = 8

type Export struct {
	Key        string       `json:"key"`
	Version    string       `json:"version"`
	ExportedAt clock.Moment `json:"exported_at"`
	Data       exported     `json:"data"`
}

type exported struct {
	Tables map[string]json.RawMessage `json:"tables"`
	Module any                        `json:"module"`
}

func ExportData(ctx context.Context, key string) (*Export, error) {
	view, err := managed(ctx, key)
	if err != nil {
		return nil, err
	}
	data := exported{Tables: map[string]json.RawMessage{}}
	tables, err := dataTables(ctx, view.declared)
	if err != nil {
		return nil, err
	}
	for _, table := range tables {
		if data.Tables[table], err = exportTable(ctx, table); err != nil {
			return nil, err
		}
	}
	if view.declared.Lifecycle.Export != nil {
		if data.Module, err = view.declared.Lifecycle.Export(ctx); err != nil {
			return nil, err
		}
	}
	kept := view.current()
	kept.ExportedAt = &kept.UpdatedAt
	if err := kept.save(ctx, "module.data_exported", map[string]any{"key": key}, nil); err != nil {
		return nil, err
	}
	return &Export{key, view.Version, clock.Moment{Time: kept.UpdatedAt}, data}, nil
}

func PurgeData(ctx context.Context, key, confirmation string) (*View, error) {
	view, err := managed(ctx, key)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(confirmation) != key {
		refused := fault.Field("type the module key to confirm", "confirm", "must be the module key")
		refused.Code = "module_confirmation_required"
		return nil, refused
	}
	kept := view.current()
	switch {
	case view.Enabled:
		return nil, fault.New(fault.Conflict, "module_enabled", "disable the module before removing its data")
	case kept.neverStored:
		return view, nil
	case !kept.exportIsCurrent():
		return nil, fault.New(fault.Conflict, "module_export_required", "export the data of the module before removing it")
	}
	tables, err := dataTables(ctx, view.declared)
	if err != nil {
		return nil, err
	}
	kept.Settings, kept.PurgedAt = settings{}, &kept.UpdatedAt
	payload := map[string]any{"key": key}
	err = kept.save(ctx, "module.data_purged", payload, nil, func(ctx context.Context, tx *database.Tx) error {
		removed, err := purge(ctx, tx, view.declared, tables)
		if err != nil {
			return err
		}
		payload["rows"] = removed
		return secrets.RemoveOwner(ctx, tx, secretOwner, key)
	})
	if err != nil {
		return nil, err
	}
	return Find(ctx, key)
}

func dataTables(ctx context.Context, declared module.Module) ([]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	query := database.NewStatement("SELECT TABLE_NAME FROM information_schema.TABLES WHERE TABLE_SCHEMA = DATABASE() AND TABLE_TYPE = 'BASE TABLE' AND (TABLE_NAME LIKE ?",
		strings.ReplaceAll(declared.Key+"_", "_", `\_`)+"%")
	if len(declared.Tables) > 0 {
		query.Add(" OR TABLE_NAME IN ").AddList(declared.Tables)
	}
	return database.Select(ctx, db, database.Value[string], query.Add(") ORDER BY TABLE_NAME"))
}

func exportTable(ctx context.Context, table string) (json.RawMessage, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	columns, err := database.All(ctx, db, database.Value[string],
		"SELECT COLUMN_NAME FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? ORDER BY ORDINAL_POSITION", table)
	if err != nil {
		return nil, err
	}
	pairs := make([]string, len(columns))
	for index, column := range columns {
		pairs[index] = "'" + column + "', " + database.Quote(column)
	}
	rows, err := database.First(ctx, db, database.Value[[]byte], "SELECT JSON_ARRAYAGG(JSON_OBJECT("+strings.Join(pairs, ", ")+")) FROM "+database.Quote(table))
	if err != nil || len(*rows) == 0 {
		return json.RawMessage("[]"), err
	}
	return *rows, nil
}

func purge(ctx context.Context, tx *database.Tx, declared module.Module, pending []string) (int64, error) {
	if declared.Lifecycle.Purge != nil {
		if err := declared.Lifecycle.Purge(ctx, tx); err != nil {
			return 0, err
		}
	}
	var removed int64
	for _, entity := range declared.Entities {
		rows, err := purgeRecords(ctx, tx, entity.Type)
		removed += rows
		if err != nil {
			return removed, err
		}
	}
	for range mostPurgePasses {
		var blocked []string
		for _, table := range pending {
			rows, err := database.Exec(ctx, tx, "DELETE FROM "+database.Quote(table))
			removed += rows
			if err != nil {
				slog.DebugContext(ctx, "purge retried", "module", declared.Key, "table", table, "error", err)
				blocked = append(blocked, table)
			}
		}
		stuck := len(blocked) == len(pending)
		if pending = blocked; stuck {
			break
		}
	}
	if len(pending) > 0 {
		return removed, fault.Newf(fault.Internal, "", "could not remove the data of %s from %s", declared.Key, strings.Join(pending, ", "))
	}
	return removed, nil
}

func purgeRecords(ctx context.Context, tx *database.Tx, kind string) (int64, error) {
	var removed int64
	for _, statement := range []string{
		"DELETE FROM custom_field_values WHERE record_type = ?",
		"DELETE FROM custom_field_multi_values WHERE record_type = ?",
		"DELETE l FROM record_relations l JOIN relationship_definitions d ON d.id = l.relationship_id WHERE d.from_type = ? OR d.to_type = ?",
	} {
		rows, err := database.Exec(ctx, tx, statement, slices.Repeat([]any{kind}, strings.Count(statement, "?"))...)
		removed += rows
		if err != nil {
			return removed, err
		}
	}
	return removed, nil
}
