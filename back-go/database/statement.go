package database

import (
	"context"
	"strings"
)

type Statement struct {
	text      strings.Builder
	arguments []any
}

func NewStatement(text string, arguments ...any) *Statement {
	return new(Statement).Add(text, arguments...)
}

func (s *Statement) Add(text string, arguments ...any) *Statement {
	s.text.WriteString(text)
	s.arguments = append(s.arguments, arguments...)
	return s
}

func (s *Statement) AddList(values []string) *Statement {
	return s.Add("("+Marks(len(values))+")", Arguments(values)...)
}

func Quote(identifier string) string { return "`" + strings.ReplaceAll(identifier, "`", "") + "`" }

func Column(alias, column string) string { return alias + "." + Quote(column) }

func Select[T any](ctx context.Context, q Querier, scan func(Row) (T, error), s *Statement) ([]T, error) {
	return All(ctx, q, scan, s.text.String(), s.arguments...)
}

func SelectFirst[T any](ctx context.Context, q Querier, scan func(Row) (T, error), s *Statement) (*T, error) {
	return First(ctx, q, scan, s.text.String(), s.arguments...)
}

func Run(ctx context.Context, q Querier, s *Statement) (int64, error) {
	return Exec(ctx, q, s.text.String(), s.arguments...)
}
