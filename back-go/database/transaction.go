package database

import (
	"context"
	"database/sql"
)

type Tx struct {
	inner        *sql.Tx
	beforeCommit []func(context.Context, *Tx) error
	afterCommit  []func(context.Context)
	attached     map[any]any
}

func (t *Tx) query(ctx context.Context, statement string, arguments ...any) (*sql.Rows, error) {
	return t.inner.QueryContext(ctx, statement, arguments...)
}

func (t *Tx) exec(ctx context.Context, statement string, arguments ...any) (sql.Result, error) {
	return t.inner.ExecContext(ctx, statement, arguments...)
}

func (t *Tx) BeforeCommit(step func(context.Context, *Tx) error) {
	t.beforeCommit = append(t.beforeCommit, step)
}

func (t *Tx) AfterCommit(step func(context.Context)) {
	t.afterCommit = append(t.afterCommit, step)
}

func (d *DB) Transaction(ctx context.Context, work func(*Tx) error) error {
	inner, err := d.pool.BeginTx(ctx, nil)
	if err != nil {
		return failure(err)
	}
	defer inner.Rollback()
	tx := &Tx{inner: inner}
	receipt := receiptIn(ctx)
	if err := receipt.claim(ctx, tx); err != nil {
		return err
	}
	defer receipt.release()
	if err := work(tx); err != nil {
		return err
	}
	for index := 0; index < len(tx.beforeCommit); index++ {
		if err := tx.beforeCommit[index](ctx, tx); err != nil {
			return err
		}
	}
	if err := inner.Commit(); err != nil {
		return failure(err)
	}
	receipt.settle()
	detached := Detached(ctx)
	for _, step := range tx.afterCommit {
		step(detached)
	}
	return nil
}

func Attached[T any](t *Tx, key any, create func() *T) *T {
	if known, ok := t.attached[key]; ok {
		return known.(*T)
	}
	if t.attached == nil {
		t.attached = map[any]any{}
	}
	created := create()
	t.attached[key] = created
	return created
}
