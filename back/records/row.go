package records

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/payload"
	"aphel/record"
)

const CodeUniqueConflict = "entity_unique_conflict"

type column struct {
	name  string
	value any
}

func argument(known *record.Field, value any) (any, error) {
	switch value := value.(type) {
	case string:
		if known.Type != field.DateTime {
			return value, nil
		}
		moment, err := time.Parse(time.RFC3339Nano, value)
		return moment.UTC(), err
	case []any, map[string]any:
		return database.JSON(value)
	}
	return value, nil
}

func columnsOf(entity *record.Entity, values record.Values, wanted func(*record.Field) bool) ([]column, error) {
	var found []column
	for index := range entity.Fields {
		known := &entity.Fields[index]
		value, given := values[known.Key]
		if !given || known.Computed != "" || !wanted(known) {
			continue
		}
		written, err := argument(known, value)
		if err != nil {
			return nil, err
		}
		found = append(found, column{known.StoredIn(), written})
	}
	return found, nil
}

func insertInto(table string, columns []column) *database.Statement {
	names, values := database.NewStatement(""), make([]any, len(columns))
	for index, known := range columns {
		if index > 0 {
			names.Add(", ")
		}
		names.Add(database.Quote(known.name))
		values[index] = known.value
	}
	return database.NewStatement("INSERT INTO "+database.Quote(table)+" (").Append(names).
		Add(") VALUES ("+database.Marks(len(columns))+")", values...)
}

func assign(s *database.Statement, columns []column) *database.Statement {
	for index, known := range columns {
		if index > 0 {
			s.Add(", ")
		}
		s.Add(database.Quote(known.name)+" = ?", known.value)
	}
	return s
}

func own(known *record.Field) bool { return known.Extension == nil }

func writeRow(ctx context.Context, tx *database.Tx, draft *record.Draft, extra map[string]any) error {
	entity := draft.Entity
	var before record.Values
	if draft.Mode == record.Updating && draft.Before != nil {
		before = draft.Before.Values
	}
	columns, err := columnsOf(entity, draft.Values, func(known *record.Field) bool {
		stored, given := before[known.Key]
		return !(given && reflect.DeepEqual(stored, draft.Values[known.Key])) && own(known) && !known.Unavailable && (!known.ReadOnly || known.Contributed())
	})
	if err != nil {
		return err
	}
	columns = slices.DeleteFunc(columns, func(known column) bool { _, replaced := extra[known.name]; return replaced })
	for _, name := range slices.Sorted(maps.Keys(extra)) {
		columns = append(columns, column{name, extra[name]})
	}
	if draft.Mode == record.Creating {
		columns = append([]column{{"id", draft.Record.ID}}, columns...)
		if entity.Storage == record.Managed {
			columns = append(columns, column{"created_by", Creator(ctx)})
		}
		return conflict(database.Run(ctx, tx, insertInto(entity.Table, columns)))
	}
	if entity.Storage == record.Managed || entity.Field(versionField) != nil {
		columns = append(columns, column{versionField, clock.Now()})
	}
	if len(columns) == 0 {
		return nil
	}
	changed := assign(database.NewStatement("UPDATE "+database.Quote(entity.Table)+" SET "), columns)
	return conflict(database.Run(ctx, tx, changed.Add(" WHERE id = ?", draft.Record.ID)))
}

func Creator(ctx context.Context) *string {
	scope, err := access.From(ctx)
	if err != nil || scope.IsSystem() {
		return nil
	}
	return &scope.UserID
}

func conflict(_ int64, err error) error {
	if database.Duplicated(err) {
		return fault.New(fault.Conflict, CodeUniqueConflict, "record violates a unique entity index")
	}
	return err
}

func sideColumns(draft *record.Draft, table string) ([]column, error) {
	var before record.Values
	if draft.Before != nil {
		before = draft.Before.Values
	}
	return columnsOf(draft.Entity, draft.Values, func(known *record.Field) bool {
		return known.Extension != nil && known.Extension.Table == table && !known.Unavailable && !reflect.DeepEqual(before[known.Key], draft.Values[known.Key])
	})
}

func writeSides(ctx context.Context, tx *database.Tx, draft *record.Draft) error {
	sides := map[string]*record.Extension{}
	for index := range draft.Entity.Fields {
		if side := draft.Entity.Fields[index].Extension; side != nil {
			sides[side.Table] = side
		}
	}
	for _, table := range slices.Sorted(maps.Keys(sides)) {
		columns, err := sideColumns(draft, table)
		if err != nil {
			return err
		}
		if len(columns) == 0 {
			continue
		}
		saved := insertInto(table, append([]column{{sides[table].RecordColumn, draft.Record.ID}}, columns...)).Add(" ON DUPLICATE KEY UPDATE ")
		if _, err := database.Run(ctx, tx, assign(saved, columns)); err != nil {
			return err
		}
	}
	return nil
}

func deleteRow(ctx context.Context, tx *database.Tx, entity *record.Entity, id string) error {
	statement := "DELETE FROM " + database.Quote(entity.Table)
	if entity.DeletedColumn != "" {
		statement = "UPDATE " + database.Quote(entity.Table) + " SET " + database.Quote(entity.DeletedColumn) + " = UTC_TIMESTAMP(6)"
		if kind, ok := entity.Handler.(*Kind); ok && kind.Stamped {
			statement += ", " + database.Quote(versionField) + " = UTC_TIMESTAMP(6)"
		}
	}
	_, err := database.Exec(ctx, tx, statement+" WHERE id = ?", id)
	return err
}

func versionOf(values record.Values) (expected *time.Time, err error) {
	written, given := values["_expected_updated_at"]
	delete(values, "_expected_updated_at")
	if !given || written == nil {
		return nil, nil
	}
	text, _ := written.(string)
	moment, problem := payload.ParseMoment(text)
	if problem != "" {
		return nil, fault.New(fault.Validation, "", "invalid record version")
	}
	return &moment, nil
}

func checkVersion(expected *time.Time, before *record.Snapshot) error {
	written, ok := before.Values[versionField].(string)
	if expected == nil || !ok {
		return nil
	}
	current, err := time.Parse(time.RFC3339Nano, written)
	if err != nil {
		return err
	}
	return crud.CheckVersion(expected, current)
}
