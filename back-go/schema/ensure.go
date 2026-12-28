package schema

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"aphel/database"
	"aphel/record"
)

const lockSeconds = 30

func EnsureAll(ctx context.Context, db *database.DB, registry *record.Registry) error {
	for _, entity := range registry.All() {
		if entity.Storage == record.Managed {
			if err := Ensure(ctx, db, entity); err != nil {
				return err
			}
		}
	}
	return ensureExtensions(ctx, db, registry)
}

func Ensure(ctx context.Context, db *database.DB, entity *record.Entity) error {
	statements, err := Statements(entity)
	if err != nil {
		return err
	}
	return locked(ctx, db, entity.Table, func(session *database.Session) error {
		if err := session.Script(ctx, statements[0]); err != nil {
			return err
		}
		if err := completeColumns(ctx, session, entity); err != nil {
			return err
		}
		for position := range entity.Indexes {
			if err := completeIndex(ctx, session, entity, &entity.Indexes[position], statements[position+1]); err != nil {
				return err
			}
		}
		return nil
	})
}

func locked(ctx context.Context, db *database.DB, table string, work func(*database.Session) error) error {
	return db.Session(ctx, func(session *database.Session) error {
		name := "aphel:schema:" + table
		acquired, err := database.First(ctx, session, database.Value[*int64], "SELECT GET_LOCK(?, ?)", name, lockSeconds)
		if err != nil {
			return err
		}
		if acquired == nil || *acquired == nil || **acquired != 1 {
			return errors.New("could not lock the entity schema")
		}
		err = work(session)
		_, released := database.First(ctx, session, database.Value[*int64], "SELECT RELEASE_LOCK(?)", name)
		return errors.Join(err, released)
	})
}

func storedColumns(ctx context.Context, session *database.Session, table string) (map[string]string, error) {
	columns := map[string]string{}
	_, err := database.All(ctx, session, func(row database.Row) (name string, err error) {
		var kind string
		err = row.Scan(&name, &kind)
		columns[name] = strings.ToLower(kind)
		return name, err
	}, "SELECT COLUMN_NAME, COLUMN_TYPE FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?", table)
	return columns, err
}

func sameType(known *record.Field, stored string) bool {
	return stored == strings.ReplaceAll(strings.ToLower(columnType(known)), "boolean", "tinyint(1)")
}

func addColumn(ctx context.Context, session *database.Session, table, column string) error {
	return session.Script(ctx, "ALTER TABLE "+database.Quote(table)+" ADD COLUMN "+column)
}

func completeColumns(ctx context.Context, session *database.Session, entity *record.Entity) error {
	stored, err := storedColumns(ctx, session, entity.Table)
	if err != nil {
		return err
	}
	for _, known := range owned(entity) {
		kind, exists := stored[known.StoredIn()]
		switch {
		case exists && !sameType(known, kind):
			return fmt.Errorf("changing the storage of field %s needs a data migration", known.Key)
		case exists:
			continue
		case known.Required:
			return fmt.Errorf("adding required field %s needs a data migration", known.Key)
		}
		if err := addColumn(ctx, session, entity.Table, database.Quote(known.StoredIn())+" "+columnType(known)+" NULL"); err != nil {
			return err
		}
	}
	if _, exists := stored[liveColumn]; entity.DeletedColumn != "" && !exists {
		return addColumn(ctx, session, entity.Table, live(entity))
	}
	return nil
}

type indexPart struct {
	column     string
	repeats    int64
	expression *string
}

func completeIndex(ctx context.Context, session *database.Session, entity *record.Entity, index *record.Index, statement string) error {
	parts, err := database.All(ctx, session, func(row database.Row) (part indexPart, err error) {
		var column *string
		if err = row.Scan(&column, &part.repeats, &part.expression); column != nil {
			part.column = *column
		}
		return part, err
	}, "SELECT COLUMN_NAME, NON_UNIQUE, EXPRESSION FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND INDEX_NAME = ? ORDER BY SEQ_IN_INDEX", entity.Table, index.Key)
	if err != nil {
		return err
	}
	if len(parts) == 0 {
		return session.Script(ctx, statement)
	}
	if !matches(entity, index, parts) {
		return fmt.Errorf("changing index %s needs a data migration", index.Key)
	}
	return nil
}

func matches(entity *record.Entity, index *record.Index, parts []indexPart) bool {
	known := many(entity, index)
	if parts[0].expression != nil || known != nil {
		return known != nil && len(parts) == 1 && parts[0].expression != nil && strings.Contains(*parts[0].expression, known.StoredIn())
	}
	columns := make([]string, len(parts))
	for position, part := range parts {
		columns[position] = part.column
	}
	return slices.Equal(columns, indexColumns(entity, index)) && (parts[0].repeats == 0) == index.Unique
}

func ensureExtensions(ctx context.Context, db *database.DB, registry *record.Registry) error {
	tables := map[string][]*record.Field{}
	for _, entity := range registry.All() {
		for index := range entity.Fields {
			if known := &entity.Fields[index]; known.Extension != nil {
				tables[known.Extension.Table] = append(tables[known.Extension.Table], known)
			}
		}
	}
	for _, table := range slices.Sorted(maps.Keys(tables)) {
		if err := locked(ctx, db, table, func(session *database.Session) error { return extension(ctx, session, table, tables[table]) }); err != nil {
			return err
		}
	}
	return nil
}

func extension(ctx context.Context, session *database.Session, table string, known []*record.Field) error {
	key := database.Quote(known[0].Extension.RecordColumn)
	if err := session.Script(ctx, "CREATE TABLE IF NOT EXISTS "+database.Quote(table)+" ("+key+" CHAR(36) NOT NULL PRIMARY KEY)"+tableSettings); err != nil {
		return err
	}
	stored, err := storedColumns(ctx, session, table)
	if err != nil {
		return err
	}
	for _, column := range known {
		kind, exists := stored[column.StoredIn()]
		if exists && !sameType(column, kind) {
			return fmt.Errorf("changing extension column %s needs a migration", column.Key)
		}
		if exists {
			continue
		}
		if err := addColumn(ctx, session, table, database.Quote(column.StoredIn())+" "+columnType(column)+" NULL"); err != nil {
			return err
		}
	}
	return nil
}
