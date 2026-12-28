package database

import (
	"context"
	"database/sql"
	"errors"

	"github.com/go-sql-driver/mysql"
)

type Session struct {
	inner *sql.Conn
}

func (s *Session) query(ctx context.Context, statement string, arguments ...any) (*sql.Rows, error) {
	return s.inner.QueryContext(ctx, statement, arguments...)
}

func (s *Session) exec(ctx context.Context, statement string, arguments ...any) (sql.Result, error) {
	return s.inner.ExecContext(ctx, statement, arguments...)
}

func (s *Session) Script(ctx context.Context, statements string) error {
	_, err := s.inner.ExecContext(ctx, statements)
	return err
}

func (d *DB) Session(ctx context.Context, work func(*Session) error) error {
	settings := d.settings.Clone()
	settings.MultiStatements = true
	return single(ctx, settings, work)
}

func (d *DB) Sibling(ctx context.Context, name string, connections int) (*DB, error) {
	settings := d.settings.Clone()
	settings.DBName = name
	return connect(ctx, settings, connections)
}

func (d *DB) Name() string { return d.settings.DBName }

func Server(ctx context.Context, address string, work func(*Session) error) error {
	settings, err := parse(address)
	if err != nil {
		return err
	}
	settings.DBName = ""
	return single(ctx, settings, work)
}

func NameOf(address string) (string, error) {
	settings, err := parse(address)
	if err != nil {
		return "", err
	}
	return settings.DBName, nil
}

func single(ctx context.Context, settings *mysql.Config, work func(*Session) error) error {
	connector, err := mysql.NewConnector(settings)
	if err != nil {
		return err
	}
	pool := sql.OpenDB(connector)
	defer pool.Close()
	inner, err := pool.Conn(ctx)
	if err != nil {
		return failure(err)
	}
	return errors.Join(work(&Session{inner}), inner.Close())
}
