package database

import (
	"cmp"
	"context"
	"database/sql"
	"sync/atomic"
)

type insideKey struct{}

type Tx struct {
	inner        *sql.Tx
	db           *DB
	finished     atomic.Bool
	beforeCommit []func(context.Context, *Tx) error
	afterCommit  []func(context.Context)
	attached     map[any]any
	attempts     int
}

func (t *Tx) query(ctx context.Context, statement string, arguments ...any) (*sql.Rows, error) {
	return t.inner.QueryContext(ctx, statement, arguments...)
}

func (t *Tx) exec(ctx context.Context, statement string, arguments ...any) (sql.Result, error) {
	return t.inner.ExecContext(ctx, statement, arguments...)
}

func (d *DB) inside(ctx context.Context) *Tx {
	if tx := Inside(ctx); tx != nil && tx.db == d {
		return tx
	}
	return nil
}

func Inside(ctx context.Context) *Tx {
	tx, _ := ctx.Value(insideKey{}).(*Tx)
	if tx == nil || tx.finished.Load() {
		return nil
	}
	return tx
}

func (t *Tx) BeforeCommit(step func(context.Context, *Tx) error) {
	t.beforeCommit = append(t.beforeCommit, step)
}

func (t *Tx) AfterCommit(step func(context.Context)) {
	t.afterCommit = append(t.afterCommit, step)
}

func (d *DB) Transaction(ctx context.Context, work func(context.Context, *Tx) error) error {
	if outer := d.inside(ctx); outer != nil {
		return outer.join(ctx, work)
	}
	inner, err := d.pool.BeginTx(ctx, nil)
	if err != nil {
		return failure(err)
	}
	tx := &Tx{inner: inner, db: d}
	defer inner.Rollback()
	defer tx.finished.Store(true)
	receipt := receiptIn(ctx)
	if err := receipt.claim(ctx, tx); err != nil {
		return err
	}
	defer receipt.release()
	within := context.WithValue(ctx, insideKey{}, tx)
	if err := work(within, tx); err != nil {
		return err
	}
	for index := 0; index < len(tx.beforeCommit); index++ {
		if err := tx.beforeCommit[index](within, tx); err != nil {
			return err
		}
	}
	if err := inner.Commit(); err != nil {
		return failure(err)
	}
	tx.finished.Store(true)
	receipt.settle()
	detached := Detached(ctx)
	for _, step := range tx.afterCommit {
		step(detached)
	}
	return nil
}

func (t *Tx) join(ctx context.Context, work func(context.Context, *Tx) error) error {
	if receiptIn(ctx) != nil {
		return severalTransactions()
	}
	refused, failed := t.Attempt(ctx, func() error { return work(ctx, t) })
	return cmp.Or(failed, refused)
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
