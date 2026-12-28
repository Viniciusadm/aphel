package fields

import (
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
	found := make(map[string]record.Values, len(records))
	if len(known) == 0 || len(records) == 0 {
		return found, nil
	}
	places := make(map[string]*field.Definition, len(known))
	ids := make([]string, len(known))
	for index, definition := range known {
		places[definition.ID], ids[index] = definition, definition.ID
	}
	filter := func(s *database.Statement) {
		s.Add(" WHERE record_type = ? AND record_id IN ", kind).AddList(records).Add(" AND field_id IN ").AddList(ids)
	}
	query := database.NewStatement("SELECT record_id, field_id, " + valueColumns +
		", CAST(NULL AS CHAR(36) CHARACTER SET utf8mb4) COLLATE utf8mb4_unicode_ci FROM custom_field_values")
	filter(query)
	query.Add(" UNION ALL SELECT record_id, field_id, NULL, NULL, NULL, NULL, NULL, NULL, NULL, option_id FROM custom_field_multi_values")
	filter(query)
	stored, err := database.Select(ctx, q, scanCell, query)
	if err != nil {
		return nil, err
	}
	chosen := map[[2]string][]string{}
	for index := range stored {
		cell := &stored[index]
		definition := places[cell.field]
		if cell.choice != nil {
			if definition.Type == field.MultiSelect {
				place := [2]string{cell.record, cell.field}
				chosen[place] = append(chosen[place], *cell.choice)
			}
			continue
		}
		if value := cell.cells.value(definition.Type); value != nil {
			put(found, cell.record, definition, value)
		}
	}
	for place, options := range chosen {
		put(found, place[0], places[place[1]], options)
	}
	return found, nil
}

func put(found map[string]record.Values, id string, definition *field.Definition, value any) {
	if found[id] == nil {
		found[id] = record.Values{}
	}
	found[id][definition.Key] = definition.JSON(value)
}

func (s *Set) Values(ctx context.Context, q database.Querier, records []string) (map[string]record.Values, error) {
	custom := s.CustomFields()
	stored := make([]*field.Definition, 0, len(custom))
	for _, known := range custom {
		if !known.IsFormula() {
			stored = append(stored, known.Definition)
		}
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
		if err := eraseValues(ctx, tx, subject, emptied); err != nil {
			return err
		}
	}
	if singles > 0 {
		single.Add(" AS new ON DUPLICATE KEY UPDATE value_text = new.value_text, value_long_text = new.value_long_text, " +
			"value_number = new.value_number, value_date = new.value_date, value_datetime = new.value_datetime, " +
			"value_bool = new.value_bool, value_option_id = new.value_option_id")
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

func eraseValues(ctx context.Context, tx *database.Tx, subject change.Ref, ids []string) error {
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
