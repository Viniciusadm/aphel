package fields

import (
	"cmp"
	"context"
	"slices"
	"time"

	"aphel/change"
	"aphel/database"
	"aphel/field"
	"aphel/record"

	"github.com/shopspring/decimal"
)

const valueColumns = "value_text, value_long_text, value_number, value_date, value_datetime, value_bool, value_option_id"

const replaceCells = " AS new ON DUPLICATE KEY UPDATE value_text = new.value_text, value_long_text = new.value_long_text, " +
	"value_number = new.value_number, value_date = new.value_date, value_datetime = new.value_datetime, " +
	"value_bool = new.value_bool, value_option_id = new.value_option_id"

type cells struct {
	text, long, option *string
	number             *decimal.Decimal
	day, moment        *time.Time
	flag               *bool
}

func cellsOf(known field.Type, value any) (filled cells) {
	switch value := value.(type) {
	case string:
		switch known.Column() {
		case field.LongTextColumn:
			filled.long = &value
		case field.OptionColumn:
			filled.option = &value
		case field.DateColumn:
			if day, err := time.Parse(field.DayLayout, value); err == nil {
				filled.day = &day
			}
		default:
			filled.text = &value
		}
	case decimal.Decimal:
		filled.number = &value
	case time.Time:
		filled.moment = &value
	case bool:
		filled.flag = &value
	}
	return filled
}

func (c *cells) arguments() []any {
	return []any{c.text, c.long, c.number, c.day, c.moment, c.flag, c.option}
}

func (c *cells) in(column field.Column) any {
	switch column {
	case field.LongTextColumn:
		return c.long
	case field.NumberColumn:
		return c.number
	case field.DateColumn:
		return c.day
	case field.MomentColumn:
		return c.moment
	case field.BoolColumn:
		return c.flag
	case field.OptionColumn:
		return c.option
	}
	return c.text
}

func (c *cells) value(known field.Type) any {
	switch known.Column() {
	case field.TextColumn:
		return held(c.text)
	case field.LongTextColumn:
		return held(c.long)
	case field.NumberColumn:
		return held(c.number)
	case field.DateColumn:
		if c.day != nil {
			return c.day.Format(field.DayLayout)
		}
	case field.MomentColumn:
		return held(c.moment)
	case field.BoolColumn:
		return held(c.flag)
	case field.OptionColumn:
		return held(c.option)
	}
	return nil
}

func held[T any](value *T) any {
	if value == nil {
		return nil
	}
	return *value
}

type storedCell struct {
	record, field string
	cells         cells
	choice        *string
}

func scanCell(row database.Row) (found storedCell, err error) {
	c := &found.cells
	err = row.Scan(&found.record, &found.field, &c.text, &c.long, &c.number, &c.day, &c.moment, &c.flag, &c.option, &found.choice)
	return found, err
}

func Values(ctx context.Context, q database.Querier, kind string, known []*field.Definition, records []string) (map[string]record.Values, error) {
	found, err := Raw(ctx, q, kind, known, records)
	for _, values := range found {
		for _, definition := range known {
			if value, stored := values[definition.Key]; stored {
				values[definition.Key] = definition.JSON(value)
			}
		}
	}
	return found, err
}

func Raw(ctx context.Context, q database.Querier, kind string, known []*field.Definition, records []string) (map[string]record.Values, error) {
	found := make(map[string]record.Values, len(records))
	if len(known) == 0 || len(records) == 0 {
		return found, nil
	}
	places := make(map[string]*field.Definition, len(known))
	ids := make([]string, len(known))
	for index, definition := range known {
		places[definition.ID], ids[index] = definition, definition.ID
	}
	stored, err := database.Select(ctx, q, scanCell, storedCells(kind, ids, records))
	if err != nil {
		return nil, err
	}
	for index := range stored {
		cell := &stored[index]
		definition := places[cell.field]
		if found[cell.record] == nil {
			found[cell.record] = record.Values{}
		}
		if cell.choice != nil {
			if definition.Type == field.MultiSelect {
				chosen, _ := found[cell.record][definition.Key].([]string)
				found[cell.record][definition.Key] = append(chosen, *cell.choice)
			}
			continue
		}
		if value := cell.cells.value(definition.Type); value != nil {
			found[cell.record][definition.Key] = value
		}
	}
	return found, nil
}

func storedCells(kind string, ids, records []string) *database.Statement {
	filter := func(s *database.Statement) {
		s.Add(" WHERE record_type = ? AND record_id IN ", kind).AddList(records).Add(" AND field_id IN ").AddList(ids)
	}
	query := database.NewStatement("SELECT record_id, field_id, " + valueColumns +
		", CAST(NULL AS CHAR(36) CHARACTER SET utf8mb4) COLLATE utf8mb4_unicode_ci FROM custom_field_values")
	filter(query)
	query.Add(" UNION ALL SELECT record_id, field_id, NULL, NULL, NULL, NULL, NULL, NULL, NULL, option_id FROM custom_field_multi_values")
	filter(query)
	return query
}

func (s *Set) Values(ctx context.Context, q database.Querier, records []string) (map[string]record.Values, error) {
	custom := s.CustomFields()
	stored := make([]*field.Definition, len(custom))
	for index, known := range custom {
		stored[index] = known.Definition
	}
	found, err := Values(ctx, q, s.Entity.Type, stored, records)
	if err != nil {
		return nil, err
	}
	for _, id := range records {
		values := make(record.Values, len(custom))
		for _, known := range custom {
			values[known.Key] = found[id][known.Key]
		}
		found[id] = values
	}
	return found, nil
}

func saveValues(ctx context.Context, tx *database.Tx, subject change.Ref, writes []pendingWrite) error {
	var emptied []string
	single := database.NewStatement("INSERT INTO custom_field_values (record_type, record_id, field_id, " + valueColumns + ") VALUES ")
	several := database.NewStatement("INSERT INTO custom_field_multi_values (record_type, record_id, field_id, option_id) VALUES ")
	singles, choices := 0, 0
	for index := range writes {
		write := &writes[index]
		options, multiple := write.value.([]string)
		if write.value == nil || multiple {
			emptied = append(emptied, write.field.ID)
		}
		for _, option := range options {
			several.Add(comma(choices)+"(?, ?, ?, ?)", subject.Type, subject.ID, write.field.ID, option)
			choices++
		}
		if write.value != nil && !multiple {
			filled := cellsOf(write.field.Type, write.value)
			single.Add(comma(singles)+"(?, ?, ?, ", subject.Type, subject.ID, write.field.ID).
				Add(database.Marks(7)+")", filled.arguments()...)
			singles++
		}
	}
	if len(emptied) > 0 {
		if err := EraseValues(ctx, tx, subject, emptied); err != nil {
			return err
		}
	}
	if singles > 0 {
		single.Add(replaceCells)
		if _, err := database.Run(ctx, tx, single); err != nil {
			return err
		}
	}
	if choices > 0 {
		_, err := database.Run(ctx, tx, several)
		return err
	}
	return nil
}

func comma(count int) string {
	if count == 0 {
		return ""
	}
	return ", "
}

var valueTables = []string{"custom_field_values", "custom_field_multi_values"}

func EraseValues(ctx context.Context, tx *database.Tx, subject change.Ref, ids []string) error {
	for _, table := range valueTables {
		erased := database.NewStatement("DELETE FROM "+table+" WHERE record_type = ? AND record_id = ? AND field_id IN ", subject.Type, subject.ID).AddList(ids)
		if _, err := database.Run(ctx, tx, erased); err != nil {
			return err
		}
	}
	return nil
}

func Erase(ctx context.Context, tx *database.Tx, subject change.Ref) error {
	for _, table := range slices.Concat([]string{uniqueTable}, valueTables) {
		if _, err := database.Exec(ctx, tx, "DELETE FROM "+table+" WHERE record_type = ? AND record_id = ?", subject.Type, subject.ID); err != nil {
			return err
		}
	}
	return nil
}

type Derived struct {
	RecordID string
	Field    *field.Definition
	Value    any
}

func SaveDerived(ctx context.Context, tx *database.Tx, kind string, values []Derived) error {
	stored := database.NewStatement("INSERT INTO custom_field_values (record_type, record_id, field_id, " + valueColumns + ") VALUES ")
	emptied := database.NewStatement("DELETE FROM custom_field_values WHERE record_type = ? AND (record_id, field_id) IN (", kind)
	kept, gone := 0, 0
	for _, derived := range values {
		if derived.Value == nil {
			emptied.Add(comma(gone)+"(?, ?)", derived.RecordID, derived.Field.ID)
			gone++
			continue
		}
		filled := cellsOf(derived.Field.Type, derived.Value)
		stored.Add(comma(kept)+"(?, ?, ?, ", kind, derived.RecordID, derived.Field.ID).Add(database.Marks(7)+")", filled.arguments()...)
		kept++
	}
	if gone > 0 {
		if _, err := database.Run(ctx, tx, emptied.Add(")")); err != nil {
			return err
		}
	}
	if kept == 0 {
		return nil
	}
	_, err := database.Run(ctx, tx, stored.Add(replaceCells))
	return err
}

func SaveParsed(ctx context.Context, tx *database.Tx, subject change.Ref, values map[*field.Definition]any) error {
	writes := make([]pendingWrite, 0, len(values))
	for known, value := range values {
		writes = append(writes, pendingWrite{field: known, value: value})
	}
	slices.SortFunc(writes, func(left, right pendingWrite) int { return cmp.Compare(left.field.ID, right.field.ID) })
	return saveValues(ctx, tx, subject, writes)
}
