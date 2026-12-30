package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/go-sql-driver/mysql"

	"aphel/fault"
	"aphel/payload"
)

const (
	duplicateEntry   = 1062
	missingReference = 1452
	lockTimeout      = 1205
	deadlock         = 1213
)

type Querier interface {
	query(ctx context.Context, statement string, arguments ...any) (*sql.Rows, error)
	exec(ctx context.Context, statement string, arguments ...any) (sql.Result, error)
}

type Row interface {
	Scan(targets ...any) error
}

func (d *DB) query(ctx context.Context, statement string, arguments ...any) (*sql.Rows, error) {
	if tx := d.inside(ctx); tx != nil {
		return tx.query(ctx, statement, arguments...)
	}
	return d.pool.QueryContext(ctx, statement, arguments...)
}

func (d *DB) exec(ctx context.Context, statement string, arguments ...any) (sql.Result, error) {
	if tx := d.inside(ctx); tx != nil {
		return tx.exec(ctx, statement, arguments...)
	}
	return d.pool.ExecContext(ctx, statement, arguments...)
}

func All[T any](ctx context.Context, q Querier, scan func(Row) (T, error), statement string, arguments ...any) ([]T, error) {
	rows, err := q.query(ctx, statement, arguments...)
	if err != nil {
		return nil, failure(err)
	}
	defer rows.Close()
	var found []T
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return nil, failure(err)
		}
		found = append(found, item)
	}
	return found, failure(rows.Err())
}

func First[T any](ctx context.Context, q Querier, scan func(Row) (T, error), statement string, arguments ...any) (*T, error) {
	found, err := All(ctx, q, scan, statement, arguments...)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0], nil
}

func Value[T any](row Row) (T, error) {
	var value T
	err := row.Scan(&value)
	return value, err
}

func Exec(ctx context.Context, q Querier, statement string, arguments ...any) (int64, error) {
	result, err := q.exec(ctx, statement, arguments...)
	if err != nil {
		return 0, failure(err)
	}
	return result.RowsAffected()
}

func Marks(count int) string {
	return strings.TrimSuffix(strings.Repeat("?, ", count), ", ")
}

func Arguments[T any](values []T) []any {
	arguments := make([]any, len(values))
	for index, value := range values {
		arguments[index] = value
	}
	return arguments
}

func Duplicated(err error) bool {
	var known *mysql.MySQLError
	return errors.As(err, &known) && known.Number == duplicateEntry
}

func Unreferenced(err error) bool {
	var known *mysql.MySQLError
	return errors.As(err, &known) && known.Number == missingReference
}

func Deadlocked(err error) bool {
	var known *mysql.MySQLError
	return errors.As(err, &known) && string(known.SQLState[:]) == "40001"
}

func Contended(err error) bool {
	var known *mysql.MySQLError
	return errors.As(err, &known) && (known.Number == deadlock || known.Number == lockTimeout)
}

func failure(err error) error {
	var known *fault.Error
	switch {
	case err == nil:
		return nil
	case errors.As(err, &known):
		return err
	case Deadlocked(err):
		return &fault.Error{
			Kind:    fault.Conflict,
			Code:    fault.CodeConcurrent,
			Message: "the record was changed by another request; retry",
			Cause:   err,
		}
	}
	return &fault.Error{Kind: fault.Persistence, Message: "the database refused the operation", Cause: err}
}

func JSON(value any) (string, error) {
	written, err := payload.Encode(value)
	if err != nil {
		return "", fault.Wrap(err, "could not write a JSON column")
	}
	return string(written), nil
}

func OptionalJSON[T any](value *T) (*string, error) {
	if value == nil {
		return nil, nil
	}
	written, err := JSON(value)
	return &written, err
}

type Stored[T any] struct{ Value T }

func (s *Stored[T]) Scan(source any) error {
	var zero T
	s.Value = zero
	switch content := source.(type) {
	case nil:
		return nil
	case []byte:
		return json.Unmarshal(content, &s.Value)
	case string:
		return json.Unmarshal([]byte(content), &s.Value)
	}
	return fmt.Errorf("a JSON column answered %T", source)
}
