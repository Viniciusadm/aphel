package settings

import (
	"context"

	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
)

const recordType = "field"

type operation struct {
	verb    string
	field   *field.Definition
	details map[string]any
	changes []change.Field
	write   func(ctx context.Context, tx *database.Tx) error
}

func (m *managed) apply(ctx context.Context, o operation) (*View, error) {
	payload := map[string]any{"record_type": o.field.RecordType, "key": o.field.Key, "field_type": o.field.TypeName()}
	for name, value := range o.details {
		payload[name] = value
	}
	err := m.commit(ctx, o.write, change.Mutation{
		Record: &change.Ref{Type: recordType, ID: o.field.ID}, Type: "field." + o.verb, Payload: payload, Changes: o.changes,
	})
	if err != nil {
		return nil, err
	}
	return m.refreshed(ctx, o.field.ID)
}

func (m *managed) commit(ctx context.Context, write func(context.Context, *database.Tx) error, mutation change.Mutation) error {
	return m.db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		tx.AfterCommit(fields.Changed)
		if err := write(ctx, tx); err != nil {
			return err
		}
		return change.Record(ctx, tx, mutation)
	})
}

func Insert(ctx context.Context, tx *database.Tx, created *field.Definition) error {
	config, err := database.JSON(created.Config.JSON())
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, tx, "INSERT INTO field_definitions (id, record_type, `key`, label, field_type, is_system, is_required, is_unique, "+
		"is_searchable, is_personal, is_sensitive, is_active, position, config) VALUES (?, ?, ?, ?, ?, FALSE, ?, ?, ?, ?, ?, TRUE, ?, ?)",
		created.ID, created.RecordType, created.Key, created.Label, created.TypeName(), created.Required, created.Unique,
		created.Searchable, created.Personal, created.Sensitive, created.Position, config)
	if database.Duplicated(err) {
		return fault.New(fault.Conflict, codeKeyTaken, "a field with this key already exists")
	}
	if err != nil {
		return err
	}
	return InsertOptions(ctx, tx, created.ID, created.Options)
}

func UpdateField(ctx context.Context, tx *database.Tx, updated *field.Definition) error {
	config, err := database.JSON(updated.Config.JSON())
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, tx, "UPDATE field_definitions SET label = ?, field_type = ?, is_required = ?, is_unique = ?, is_searchable = ?, "+
		"is_personal = ?, is_sensitive = ?, is_active = ?, config = ?, updated_at = UTC_TIMESTAMP(6) WHERE id = ?",
		updated.Label, updated.TypeName(), updated.Required, updated.Unique, updated.Searchable, updated.Personal, updated.Sensitive,
		updated.Active, config, updated.ID)
	return err
}

func InsertOptions(ctx context.Context, tx *database.Tx, id string, options []field.Option) error {
	if len(options) == 0 {
		return nil
	}
	s := database.NewStatement("INSERT INTO field_options (id, field_id, value, label, color, position, is_active) VALUES ")
	for index, option := range options {
		if index > 0 {
			s.Add(", ")
		}
		s.Add("(?, ?, ?, ?, ?, ?, ?)", option.ID, id, option.Value, option.Label, option.Color, option.Position, option.Active)
	}
	_, err := database.Run(ctx, tx, s)
	if database.Duplicated(err) {
		return fault.New(fault.Conflict, codeOptionTaken, "the option value already exists")
	}
	return err
}

func UpdateOption(ctx context.Context, tx *database.Tx, id string, option *field.Option) error {
	if _, err := database.Exec(ctx, tx, "UPDATE field_options SET label = ?, color = ?, is_active = ? WHERE field_id = ? AND id = ?",
		option.Label, option.Color, option.Active, id, option.ID); err != nil {
		return err
	}
	return touch(ctx, tx, id)
}

func touch(ctx context.Context, tx *database.Tx, id string) error {
	_, err := database.Exec(ctx, tx, "UPDATE field_definitions SET updated_at = UTC_TIMESTAMP(6) WHERE id = ?", id)
	return err
}

func reorder(ctx context.Context, tx *database.Tx, table, owner, value string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	s := database.NewStatement("UPDATE " + table + " SET position = CASE id")
	for position, id := range ids {
		s.Add(" WHEN ? THEN ?", id, position)
	}
	_, err := database.Run(ctx, tx, s.Add(" ELSE position END WHERE "+owner+" = ?", value))
	return err
}

func arranged(written, known []string) ([]string, error) {
	pending := make(map[string]bool, len(known))
	for _, id := range known {
		pending[id] = true
	}
	ids := make([]string, 0, len(written))
	for _, text := range written {
		id, _ := clock.ParseID(text)
		if !pending[id] {
			break
		}
		delete(pending, id)
		ids = append(ids, id)
	}
	if len(ids) != len(written) || len(pending) > 0 {
		return nil, fault.Field("invalid order", "ids", "must list every id exactly once")
	}
	return ids, nil
}
