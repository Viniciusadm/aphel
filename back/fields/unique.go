package fields

import (
	"context"

	"aphel/change"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/record"
)

const (
	uniqueTable = "custom_field_unique_values"
	uniqueKey   = "CASE WHEN v.value_text IS NOT NULL THEN SHA2(CONCAT('t:', LOWER(v.value_text)), 256) " +
		"ELSE SHA2(CONCAT('n:', CAST(v.value_number AS CHAR)), 256) END"
	hasKey = "(v.value_text IS NOT NULL OR v.value_number IS NOT NULL)"

	CodeDuplicated = "duplicated_values"
)

func reservable(known *field.Definition) bool { return known.Unique && known.Type.Unique() }

func lockField(ctx context.Context, tx *database.Tx, id string) error {
	locked := database.Attached(tx, lockedFieldsKey{}, func() *lockedFields { return &lockedFields{} })
	if (*locked)[id] {
		return nil
	}
	_, err := database.First(ctx, tx, database.Value[string], "SELECT id FROM field_definitions WHERE id = ? FOR UPDATE", id)
	(*locked)[id] = true
	return err
}

type (
	lockedFields    map[string]bool
	lockedFieldsKey struct{}
)

func onlyLive(s *database.Statement, entity *record.Entity) {
	if entity.DeletedColumn != "" {
		s.Add(" AND NOT EXISTS (SELECT 1 FROM " + database.Quote(entity.Table) + " r WHERE r.id = v.record_id AND " +
			database.Column("r", entity.DeletedColumn) + " IS NOT NULL)")
	}
}

func taken(ctx context.Context, tx *database.Tx, entity *record.Entity, subject change.Ref, write *pendingWrite) (bool, error) {
	column := write.field.Type.Column()
	if column == field.OptionsColumn {
		return false, nil
	}
	if err := lockField(ctx, tx, write.field.ID); err != nil {
		return false, err
	}
	filled := cellsOf(write.field.Type, write.value)
	query := database.NewStatement("SELECT EXISTS(SELECT 1 FROM custom_field_values v WHERE v.field_id = ? AND v."+string(column)+
		" = ? AND NOT (v.record_type = ? AND v.record_id = ?)", write.field.ID, filled.in(column), subject.Type, subject.ID)
	onlyLive(query, entity)
	found, err := database.SelectFirst(ctx, tx, database.Value[bool], query.Add(")"))
	return found != nil && *found, err
}

func releaseUnique(ctx context.Context, tx *database.Tx, subject change.Ref, id string) error {
	_, err := database.Exec(ctx, tx, "DELETE FROM "+uniqueTable+" WHERE record_type = ? AND record_id = ? AND field_id = ?", subject.Type, subject.ID, id)
	return err
}

func ReleaseUnique(ctx context.Context, tx *database.Tx, subject change.Ref) error {
	_, err := database.Exec(ctx, tx, "DELETE FROM "+uniqueTable+" WHERE record_type = ? AND record_id = ?", subject.Type, subject.ID)
	return err
}

func notUnique(known *field.Definition) error {
	return fault.Field(invalidValues, CustomPath(known.Key), field.NotUnique)
}

func reserve(ctx context.Context, tx *database.Tx, entity *record.Entity, subject change.Ref, known *field.Definition) error {
	if !reservable(known) {
		return nil
	}
	if err := lockField(ctx, tx, known.ID); err != nil {
		return err
	}
	if err := releaseUnique(ctx, tx, subject, known.ID); err != nil {
		return err
	}
	key, err := database.First(ctx, tx, database.Value[string], "SELECT "+uniqueKey+" FROM custom_field_values v "+
		"WHERE v.record_type = ? AND v.record_id = ? AND v.field_id = ? AND "+hasKey, subject.Type, subject.ID, known.ID)
	if err != nil || key == nil {
		return err
	}
	holder, err := database.First(ctx, tx, scanRef,
		"SELECT record_type, record_id FROM "+uniqueTable+" WHERE field_id = ? AND value_key = ? FOR UPDATE", known.ID, *key)
	if err != nil {
		return err
	}
	if holder != nil {
		if held, err := stillHolds(ctx, tx, entity, *holder, known.ID, *key); err != nil {
			return err
		} else if held {
			return notUnique(known)
		}
		if _, err := database.Exec(ctx, tx, "DELETE FROM "+uniqueTable+" WHERE field_id = ? AND value_key = ?", known.ID, *key); err != nil {
			return err
		}
	}
	_, err = database.Exec(ctx, tx, "INSERT INTO "+uniqueTable+" (field_id, value_key, record_type, record_id) VALUES (?, ?, ?, ?)",
		known.ID, *key, subject.Type, subject.ID)
	if database.Duplicated(err) {
		return notUnique(known)
	}
	return err
}

func scanRef(row database.Row) (found change.Ref, err error) {
	err = row.Scan(&found.Type, &found.ID)
	return found, err
}

func stillHolds(ctx context.Context, tx *database.Tx, entity *record.Entity, holder change.Ref, id, key string) (bool, error) {
	if holder.Type != entity.Type {
		return false, nil
	}
	query := database.NewStatement("SELECT 1 FROM "+database.Quote(entity.Table)+" r JOIN custom_field_values v ON v.record_id = r.id "+
		"WHERE r.id = ? AND v.record_type = ? AND v.field_id = ? AND "+uniqueKey+" = ?", holder.ID, holder.Type, id, key)
	if entity.DeletedColumn != "" {
		query.Add(" AND " + database.Column("r", entity.DeletedColumn) + " IS NULL")
	}
	found, err := database.SelectFirst(ctx, tx, database.Value[int], query.Add(" FOR SHARE"))
	return found != nil, err
}

func ReserveUnique(ctx context.Context, tx *database.Tx, entity *record.Entity, subject change.Ref) error {
	definitions, err := Definitions(ctx, entity.Type)
	if err != nil {
		return err
	}
	for index := range definitions {
		if known := &definitions[index]; !known.System && known.Active {
			if err := reserve(ctx, tx, entity, subject, known); err != nil {
				return err
			}
		}
	}
	return nil
}

func RebuildUnique(ctx context.Context, tx *database.Tx, entity *record.Entity, known *field.Definition) error {
	if err := lockField(ctx, tx, known.ID); err != nil {
		return err
	}
	if _, err := database.Exec(ctx, tx, "DELETE FROM "+uniqueTable+" WHERE field_id = ?", known.ID); err != nil || !reservable(known) {
		return err
	}
	filled := database.NewStatement("INSERT INTO "+uniqueTable+" (field_id, value_key, record_type, record_id) SELECT v.field_id, "+
		uniqueKey+", v.record_type, v.record_id FROM custom_field_values v WHERE v.field_id = ? AND "+hasKey, known.ID)
	onlyLive(filled, entity)
	_, err := database.Run(ctx, tx, filled)
	if database.Duplicated(err) {
		return fault.Newf(fault.Conflict, CodeDuplicated, "existing records share values of %s, so it cannot be unique", known.Key)
	}
	return err
}

func Duplicates(ctx context.Context, q database.Querier, entity *record.Entity, known *field.Definition) (bool, error) {
	column := string(known.Type.Column())
	if known.Type.Column() == field.OptionsColumn {
		return false, nil
	}
	query := database.NewStatement("SELECT 1 FROM custom_field_values v WHERE v.field_id = ? AND v."+column+" IS NOT NULL", known.ID)
	onlyLive(query, entity)
	found, err := database.SelectFirst(ctx, q, database.Value[int], query.Add(" GROUP BY v."+column+" HAVING COUNT(*) > 1 LIMIT 1"))
	return found != nil, err
}

func DuplicatedRecords(ctx context.Context, q database.Querier, entity *record.Entity, known *field.Definition, most int) ([]string, error) {
	if !known.Type.Unique() {
		return nil, nil
	}
	query := database.NewStatement("SELECT v.record_id FROM custom_field_values v JOIN (SELECT "+uniqueKey+" AS value_key FROM custom_field_values v WHERE v.field_id = ?", known.ID)
	onlyLive(query, entity)
	query.Add(" AND "+hasKey+" GROUP BY value_key HAVING COUNT(*) > 1) d ON d.value_key = "+uniqueKey+" WHERE v.field_id = ?", known.ID)
	onlyLive(query, entity)
	return database.Select(ctx, q, database.Value[string], query.Add(" ORDER BY v.record_id LIMIT ?", most))
}
