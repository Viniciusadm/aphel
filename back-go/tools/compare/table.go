package main

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

type column struct {
	name string
	kind string
	key  bool
}

type row []sql.NullString

type Table struct {
	name    string
	columns []column
	rows    []row
}

func loadTable(ctx context.Context, db *sql.DB, schema, name string) (*Table, error) {
	table := &Table{name: name}
	err := query(ctx, db, func(rows *sql.Rows) error {
		var field column
		if err := rows.Scan(&field.name, &field.kind, &field.key); err != nil {
			return err
		}
		table.columns = append(table.columns, field)
		return nil
	}, `SELECT column_name, data_type, column_key = 'PRI' FROM information_schema.columns
		WHERE table_schema = ? AND table_name = ? ORDER BY ordinal_position`, schema, name)
	if err != nil {
		return nil, err
	}
	var order []string
	for index, field := range table.columns {
		if field.key {
			order = append(order, fmt.Sprint(index+1))
		}
	}
	statement := fmt.Sprintf("SELECT * FROM `%s`.`%s`", schema, name)
	if name == "jobs" {
		statement += fmt.Sprintf(withoutPluginNotices, schema)
	}
	if len(order) > 0 {
		statement += " ORDER BY " + strings.Join(order, ", ")
	}
	err = query(ctx, db, func(rows *sql.Rows) error {
		values := make(row, len(table.columns))
		targets := make([]any, len(values))
		for index := range values {
			targets[index] = &values[index]
		}
		if err := rows.Scan(targets...); err != nil {
			return err
		}
		table.rows = append(table.rows, values)
		return nil
	}, statement)
	return table, err
}

func query(ctx context.Context, db *sql.DB, each func(*sql.Rows) error, statement string, arguments ...any) error {
	rows, err := db.QueryContext(ctx, statement, arguments...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := each(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (t *Table) key(values row, translate func(string) string) string {
	var key strings.Builder
	for index, field := range t.columns {
		if field.key {
			key.WriteString(translate(values[index].String))
			key.WriteByte(0)
		}
	}
	return key.String()
}

func (t *Table) describe(values row) string {
	var parts []string
	for index, field := range t.columns {
		if values[index].Valid {
			parts = append(parts, field.name+"="+clip(values[index].String))
		}
	}
	return strings.Join(parts, " ")
}

const withoutPluginNotices = " WHERE NOT (kind = 'event.consume' AND payload->>'$.consumer' = 'webhooks.outgoing' AND EXISTS (" +
	"SELECT 1 FROM `%s`.domain_events e WHERE e.id = jobs.payload->>'$.event_id' AND e.event_type LIKE 'plugin.%%' AND e.event_type NOT LIKE 'plugin.%%.%%'))"

func (t *Table) optional(values row) bool {
	fields := map[string]sql.NullString{}
	for index, field := range t.columns {
		fields[field.name] = values[index]
	}
	if t.name == "leads_contact_extension" {
		return !fields["lifecycle_stage"].Valid
	}
	if t.name != "jobs" {
		return false
	}
	document, err := decode([]byte(fields["payload"].String))
	if err != nil {
		return false
	}
	payload, _ := document.(map[string]any)
	if fields["kind"].String == "outbox.dispatch" {
		return true
	}
	consumer, _ := payload["consumer"].(string)
	return fields["finished_at"].Valid && fields["kind"].String == "event.consume" && (consumer == "automations.trigger" || consumer == "wasm_runtime.events" || notPorted.consumers[consumer])
}

func compareTables(m *Matcher, left, right *Table) []Difference {
	if notPorted.tables[left.name] {
		return nil
	}
	if !slices.Equal(left.columns, right.columns) {
		return []Difference{{left.name, fmt.Sprint(left.columns), fmt.Sprint(right.columns)}}
	}
	var differences []Difference
	pairedLeft, pairedRight := pairByKey(m, left, right)
	for before, after := range pairedLeft {
		if after >= 0 {
			differences = append(differences, compareRows(m, left, before, left.rows[before], right.rows[after])...)
		}
	}
	pair := func(limit int) {
		for before := range left.rows {
			if pairedLeft[before] >= 0 || limit > 0 && left.optional(left.rows[before]) {
				continue
			}
			after := closest(m, left, left.rows[before], right.rows, pairedRight, limit)
			if after < 0 || limit > 0 && right.optional(right.rows[after]) {
				continue
			}
			pairedLeft[before], pairedRight[after] = after, true
			differences = append(differences, compareRows(m, left, before, left.rows[before], right.rows[after])...)
		}
	}
	pair(0)
	pair(max(1, len(left.columns)/3))
	for before, after := range pairedLeft {
		if after < 0 && !left.optional(left.rows[before]) {
			differences = append(differences, Difference{left.name, left.describe(left.rows[before]), "(sem linha)"})
		}
	}
	for after, paired := range pairedRight {
		if !paired && !right.optional(right.rows[after]) {
			differences = append(differences, Difference{left.name, "(sem linha)", right.describe(right.rows[after])})
		}
	}
	return differences
}

func pairByKey(m *Matcher, left, right *Table) ([]int, []bool) {
	paired := make([]int, len(left.rows))
	taken := make([]bool, len(right.rows))
	positions := map[string]int{}
	for index, values := range right.rows {
		if key := right.key(values, func(text string) string { return text }); key != "" {
			positions[key] = index
		}
	}
	for index, values := range left.rows {
		paired[index] = -1
		if position, ok := positions[left.key(values, m.Translate)]; ok {
			paired[index], taken[position] = position, true
		}
	}
	return paired, taken
}

func closest(m *Matcher, table *Table, values row, candidates []row, taken []bool, limit int) int {
	best, fewest := -1, limit+1
	for index, candidate := range candidates {
		if taken[index] {
			continue
		}
		var pending []pair
		mismatches := 0
		for position := range values {
			if values[position].Valid != candidate[position].Valid {
				mismatches++
				continue
			}
			var ok bool
			if pending, ok = m.try(values[position].String, candidate[position].String, pending); !ok {
				mismatches++
			}
		}
		if mismatches < fewest {
			best, fewest = index, mismatches
		}
	}
	return best
}

func compareRows(m *Matcher, table *Table, position int, left, right row) []Difference {
	var differences []Difference
	for index, field := range table.columns {
		path := fmt.Sprintf("%s[%d].%s", table.name, position, field.name)
		before, after := left[index], right[index]
		switch {
		case table.name == "audit_logs" && field.name == "ip" && !before.Valid, field.name == measuredTime:
			continue
		case before.Valid != after.Valid:
			differences = append(differences, Difference{path, nullable(before), nullable(after)})
		case !before.Valid:
		case field.kind == "json":
			differences = append(differences, compareJSON(m, path, before.String, after.String)...)
		case !utf8.ValidString(before.String) && !utf8.ValidString(after.String):
			if len(before.String) != len(after.String) {
				differences = append(differences, Difference{path, sizeOf(before.String), sizeOf(after.String)})
			}
		case !m.Text(before.String, after.String):
			differences = append(differences, Difference{path, before.String, after.String})
		}
	}
	return differences
}

func sizeOf(data string) string {
	return fmt.Sprintf("%d bytes", len(data))
}

func compareJSON(m *Matcher, path, left, right string) []Difference {
	before, beforeErr := decode([]byte(left))
	after, afterErr := decode([]byte(right))
	if beforeErr != nil || afterErr != nil {
		return []Difference{{path, left, right}}
	}
	return compareValues(m, path, before, after)
}

func nullable(value sql.NullString) string {
	if !value.Valid {
		return "NULL"
	}
	return value.String
}
