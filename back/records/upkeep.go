package records

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"aphel/change"
	"aphel/database"
	"aphel/fault"
	"aphel/record"
	"aphel/tenant"
)

type TextMatch struct {
	Equal    string
	Contains []string
	Digits   []string
}

func (m TextMatch) add(s *database.Statement, expression string) {
	if m.Equal != "" {
		s.Add("LOWER("+expression+") = ?", strings.ToLower(m.Equal))
		return
	}
	s.Add("(FALSE")
	for _, text := range m.Contains {
		s.Add(" OR ").AddLike("LOWER("+expression+")", strings.ToLower(text))
	}
	for _, text := range m.Digits {
		s.Add(" OR ").AddLike("REGEXP_REPLACE("+expression+", '[^0-9]', '')", text)
	}
	s.Add(")")
}

func MatchingColumn(ctx context.Context, q database.Querier, entity *record.Entity, column string, match TextMatch, limit int) ([]string, error) {
	if !slices.ContainsFunc(entity.Fields, func(known record.Field) bool { return known.StoredIn() == column }) {
		return nil, errors.New("field column is not declared by the entity")
	}
	s := database.NewStatement("SELECT r.id FROM " + database.Quote(entity.Table) + " r WHERE ")
	match.add(s, database.Column("r", column))
	entity.Parted(s, "r")
	return database.Select(ctx, q, database.Value[string], s.Add(" ORDER BY id LIMIT ?", limit))
}

func MatchingCustom(ctx context.Context, q database.Querier, entity *record.Entity, fieldID string, match TextMatch, limit int) ([]string, error) {
	s := database.NewStatement("SELECT v.record_id AS id FROM custom_field_values v JOIN field_definitions f ON f.id = v.field_id AND f.record_type = v.record_type "+
		"WHERE v.record_type = ? AND v.field_id = ? AND ", entity.Type, fieldID)
	match.add(s, "COALESCE(v.value_text, v.value_long_text)")
	return database.Select(ctx, q, database.Value[string], s.Add(" ORDER BY id LIMIT ?", limit))
}

func Existing(ctx context.Context, q database.Querier, entity *record.Entity, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	s := database.NewStatement("SELECT r.id FROM " + database.Quote(entity.Table) + " r WHERE r.id IN ").AddList(ids)
	entity.Parted(s, "r")
	return database.Select(ctx, q, database.Value[string], s)
}

type Inspected struct {
	*record.Snapshot
	ArchivedAt, DeletedAt *time.Time
}

func Inspect(ctx context.Context, entity *record.Entity, id string) (*Inspected, error) {
	found, err := Read(ctx, entity, id)
	if err != nil || found == nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	column := func(name string) string {
		if name == "" {
			return "NULL"
		}
		return database.Column("r", name)
	}
	s := database.NewStatement("SELECT "+column(entity.ArchivedColumn)+", "+column(entity.DeletedColumn)+" FROM "+database.Quote(entity.Table)+" r WHERE r.id = ?", id)
	entity.Parted(s, "r")
	inspected := &Inspected{Snapshot: found}
	_, err = database.SelectFirst(ctx, db, func(row database.Row) (bool, error) {
		return true, row.Scan(&inspected.ArchivedAt, &inspected.DeletedAt)
	}, s)
	return inspected, err
}

type Assignment struct {
	Column string
	Value  *string
}

func WriteTexts(ctx context.Context, tx *database.Tx, entity *record.Entity, id string, assignments []Assignment) (bool, error) {
	if len(assignments) == 0 {
		return false, nil
	}
	s := database.NewStatement("UPDATE " + database.Quote(entity.Table) + " r SET ")
	for index, assignment := range assignments {
		if !slices.ContainsFunc(entity.Fields, func(known record.Field) bool { return known.Writable() && known.StoredIn() == assignment.Column }) {
			return false, errors.New("stored text column is not declared by the entity")
		}
		if index > 0 {
			s.Add(", ")
		}
		s.Add(database.Quote(assignment.Column)+" = ?", assignment.Value)
	}
	return touched(ctx, tx, entity, s.Add(" WHERE r.id = ?", id))
}

func touched(ctx context.Context, tx *database.Tx, entity *record.Entity, s *database.Statement) (bool, error) {
	entity.Parted(s, "r")
	count, err := database.Run(ctx, tx, s)
	return count > 0, err
}

func MarkDeleted(ctx context.Context, tx *database.Tx, entity *record.Entity, id string, at time.Time) (bool, error) {
	if entity.DeletedColumn == "" {
		return false, nil
	}
	column := database.Quote(entity.DeletedColumn)
	return touched(ctx, tx, entity, database.NewStatement("UPDATE "+database.Quote(entity.Table)+" r SET "+column+" = COALESCE("+column+", ?) WHERE r.id = ?", at, id))
}

func MarkArchived(ctx context.Context, tx *database.Tx, entity *record.Entity, id string, at time.Time) (bool, error) {
	if entity.DeletedColumn == "" || entity.ArchivedColumn == "" {
		return false, nil
	}
	deleted, archived := database.Quote(entity.DeletedColumn), database.Quote(entity.ArchivedColumn)
	return touched(ctx, tx, entity, database.NewStatement("UPDATE "+database.Quote(entity.Table)+" r SET "+archived+" = ? WHERE r.id = ? AND "+deleted+" IS NULL AND "+archived+" IS NULL", at, id))
}

func Purge(ctx context.Context, tx *database.Tx, entity *record.Entity, id string) (bool, error) {
	s := database.NewStatement("DELETE r FROM "+database.Quote(entity.Table)+" r WHERE r.id = ?", id)
	if entity.DeletedColumn != "" {
		s.Add(" AND " + database.Column("r", entity.DeletedColumn) + " IS NOT NULL")
	}
	return touched(ctx, tx, entity, s)
}

func Restore(ctx context.Context, tx *database.Tx, entity *record.Entity, id string) (bool, error) {
	column := database.Column("r", entity.DeletedColumn)
	s := database.NewStatement("UPDATE "+database.Quote(entity.Table)+" r SET "+column+" = NULL WHERE r.id = ? AND "+column+" IS NOT NULL", id)
	restored, err := touched(ctx, tx, entity, s)
	return restored, conflict(0, err)
}

func LockVersion(ctx context.Context, tx *database.Tx, entity *record.Entity, id string) (*time.Time, error) {
	known := entity.Field(versionField)
	if known == nil {
		return nil, errors.New("the entity has no stored record version")
	}
	s := database.NewStatement("SELECT "+database.Column("r", known.StoredIn())+" FROM "+database.Quote(entity.Table)+" r WHERE r.id = ?", id)
	entity.Parted(s, "r")
	if entity.DeletedColumn != "" {
		s.Add(" AND " + database.Column("r", entity.DeletedColumn) + " IS NULL")
	}
	return database.SelectFirst(ctx, tx, database.Value[time.Time], s.Add(" FOR UPDATE"))
}

func PurgeKind(ctx context.Context, tx *database.Tx, kind string) (removed int64, err error) {
	for _, s := range []*database.Statement{
		database.NewStatement("DELETE FROM custom_field_values WHERE record_type = ?", kind),
		database.NewStatement("DELETE FROM custom_field_multi_values WHERE record_type = ?", kind),
		database.NewStatement("DELETE l FROM record_relations l JOIN relationship_definitions d ON d.id = l.relationship_id WHERE d.from_type = ? OR d.to_type = ?", kind, kind),
	} {
		count, err := database.Run(ctx, tx, s)
		if err != nil {
			return removed, err
		}
		removed += count
	}
	return removed, nil
}

type Moved struct {
	Attachments   int64
	References    int64
	Relationships int64
}

func MoveReferences(ctx context.Context, tx *database.Tx, from change.Ref, to string) (moved Moved, err error) {
	if from.ID == to {
		return moved, fault.New(fault.Validation, "", "reference merge targets must differ")
	}
	run := func(count *int64, statement string, arguments ...any) {
		if err != nil {
			return
		}
		var affected int64
		affected, err = database.Exec(ctx, tx, statement, arguments...)
		if count != nil {
			*count += affected
		}
	}
	run(&moved.Attachments, "UPDATE IGNORE attachments SET record_id = ? WHERE record_type = ? AND record_id = ?", to, from.Type, from.ID)
	run(nil, "DELETE FROM attachments WHERE record_type = ? AND record_id = ?", from.Type, from.ID)
	run(&moved.References, "UPDATE custom_field_values v JOIN field_definitions f ON f.id = v.field_id SET v.value_text = ? WHERE f.field_type = 'record' "+
		"AND JSON_UNQUOTE(JSON_EXTRACT(f.config, '$.target_record_type')) = ? AND v.value_text = ?", to, from.Type, from.ID)
	for _, side := range [][2]string{{"from_id", "from_type"}, {"to_id", "to_type"}} {
		joined := "record_relations l JOIN relationship_definitions d ON d.id = l.relationship_id "
		run(&moved.Relationships, "UPDATE IGNORE "+joined+"SET l."+side[0]+" = ? WHERE d."+side[1]+" = ? AND l."+side[0]+" = ?", to, from.Type, from.ID)
		run(nil, "DELETE l FROM "+joined+"WHERE d."+side[1]+" = ? AND l."+side[0]+" = ?", from.Type, from.ID)
	}
	return moved, err
}

func mergeable(entity *record.Entity) error {
	if entity.Custom == nil {
		return errors.New("native record merges require an owner capability")
	}
	return nil
}

func CopyColumns(ctx context.Context, tx *database.Tx, entity *record.Entity, from, to string, columns []string, now time.Time) error {
	if err := mergeable(entity); err != nil || len(columns) == 0 {
		return err
	}
	if from == to {
		return fault.New(fault.Validation, "", "merge targets must differ")
	}
	table := database.Quote(entity.Table)
	s := database.NewStatement("UPDATE "+table+" p JOIN "+table+" d ON d.id = ? SET ", from)
	for index, column := range columns {
		if !slices.ContainsFunc(entity.Fields, func(known record.Field) bool { return known.StoredIn() == column && copied(entity, &known) }) {
			return fault.New(fault.Validation, "", "invalid custom merge column")
		}
		if index > 0 {
			s.Add(", ")
		}
		s.Add(database.Column("p", column) + " = " + database.Column("d", column))
	}
	if version := entity.Field(versionField); version != nil {
		s.Add(", "+database.Column("p", version.StoredIn())+" = ?", now)
	}
	s.Add(" WHERE p.id = ?", to)
	for _, alias := range []string{"p", "d"} {
		if entity.DeletedColumn != "" {
			s.Add(" AND " + database.Column(alias, entity.DeletedColumn) + " IS NULL")
		}
		entity.Parted(s, alias)
	}
	_, err := database.Run(ctx, tx, s)
	return err
}

func copied(entity *record.Entity, known *record.Field) bool {
	column := known.StoredIn()
	parted := entity.Partition != nil && entity.Partition.Column == column
	return known.Computed == "" && known.Extension == nil && !known.Contributed() && !parted && !slices.Contains(entity.Locked, known.Key) &&
		column != entity.DeletedColumn && column != entity.ArchivedColumn &&
		!slices.Contains([]string{"id", "created_by", "created_at", versionField}, known.Key)
}

func Retire(ctx context.Context, tx *database.Tx, entity *record.Entity, id string, now time.Time) error {
	if err := mergeable(entity); err != nil {
		return err
	}
	if entity.DeletedColumn == "" {
		return errors.New("custom merge retirement requires soft deletion")
	}
	deleted := database.Column("r", entity.DeletedColumn)
	_, err := touched(ctx, tx, entity, database.NewStatement("UPDATE "+database.Quote(entity.Table)+" r SET "+deleted+" = ? WHERE r.id = ? AND "+deleted+" IS NULL", now, id))
	return err
}
