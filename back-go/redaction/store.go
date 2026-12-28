package redaction

import (
	"context"
	"strings"

	"aphel/change"
	"aphel/database"
)

const redactedAtOnce = 500

func AddRefs(s *database.Statement, kindColumn, idColumn string, subjects []change.Ref) {
	s.Add("(")
	for index, subject := range subjects {
		if index > 0 {
			s.Add(" OR ")
		}
		s.Add("("+kindColumn+" = ? AND "+idColumn+" = ?)", subject.Type, subject.ID)
	}
	s.Add(")")
}

func (s *Subject) AddMatch(statement *database.Statement, expression string) {
	switch {
	case s.Email != "":
		statement.Add("LOWER("+expression+") LIKE ?", database.Containing(s.Email))
		return
	case s.Text != "":
		statement.Add(expression+" LIKE ?", database.Containing(s.Text))
		return
	}
	numbers := s.PhoneDigits()
	if len(numbers) == 0 {
		statement.Add("FALSE")
		return
	}
	statement.Add("(")
	for index, number := range numbers {
		if index > 0 {
			statement.Add(" OR ")
		}
		statement.Add("REGEXP_REPLACE("+expression+", '[^0-9]', '') LIKE ?", database.Containing(number))
	}
	statement.Add(")")
}

func TableExists(ctx context.Context, q database.Querier, table string) (bool, error) {
	found, err := database.First(ctx, q, database.Value[bool], "SELECT EXISTS(SELECT 1 FROM information_schema.TABLES WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?)", table)
	return found != nil && *found, err
}

type stored struct {
	id      string
	content *string
}

func (r *Redaction) Rewrite(ctx context.Context, tx *database.Tx, table, column string) (updated int, err error) {
	mentioned := r.Mentions()
	values := mentioned.Values()
	if len(values) == 0 {
		return 0, nil
	}
	table, column = database.Quote(table), database.Quote(column)
	text := "CAST(" + column + " AS CHAR)"
	conditions := strings.TrimSuffix(strings.Repeat("LOWER("+text+") LIKE ? OR ", len(values)), " OR ")
	for after := ""; ; {
		s := database.NewStatement("SELECT id, "+text+" AS content FROM "+table+" WHERE id > ? AND (", after)
		patterns := make([]any, len(values))
		for index, value := range values {
			patterns[index] = database.Containing(value)
		}
		s.Add(conditions, patterns...).Add(") ORDER BY id LIMIT ? FOR UPDATE", redactedAtOnce)
		rows, err := database.Select(ctx, tx, func(row database.Row) (found stored, err error) {
			return found, row.Scan(&found.id, &found.content)
		}, s)
		if err != nil {
			return updated, err
		}
		for _, row := range rows {
			after = row.id
			if row.content == nil {
				continue
			}
			redacted, changed := mentioned.ApplyText(*row.content)
			if !changed {
				continue
			}
			if _, err := database.Exec(ctx, tx, "UPDATE "+table+" SET "+column+" = ? WHERE id = ?", redacted, row.id); err != nil {
				return updated, err
			}
			updated++
		}
		if len(rows) < redactedAtOnce {
			return updated, nil
		}
	}
}
