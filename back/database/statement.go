package database

import (
	"context"
	"fmt"
	"strings"
	"time"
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

func (s *Statement) String() string { return fmt.Sprintf("%s%#v", s.text.String(), s.arguments) }

func (s *Statement) Append(other *Statement) *Statement {
	return s.Add(other.text.String(), other.arguments...)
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

func (s *Statement) AddPeriod(column string, from, to *time.Time) *Statement {
	if from != nil {
		s.Add(" AND "+column+" >= ?", *from)
	}
	if to != nil {
		s.Add(" AND "+column+" <= ?", *to)
	}
	return s
}

var likeEscapes = strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")

func Containing(text string) string { return "%" + likeEscapes.Replace(text) + "%" }

func (s *Statement) AddLike(column, text string) *Statement {
	return s.Add(column+" LIKE ? ESCAPE '!'", Containing(text))
}
