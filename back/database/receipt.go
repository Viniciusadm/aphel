package database

import (
	"context"
	"sync/atomic"

	"aphel/fault"
)

const (
	CodeSeveralTransactions = "mutation_multiple_transactions"
	CodeAlreadyApplied      = "mutation_already_applied"
)

type receipt struct {
	id        string
	active    atomic.Bool
	committed atomic.Bool
}

type receiptKey struct{}

func Once(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, receiptKey{}, &receipt{id: id})
}

func Detached(ctx context.Context) context.Context {
	if receiptIn(ctx) == nil {
		return ctx
	}
	return context.WithValue(ctx, receiptKey{}, (*receipt)(nil))
}

func receiptIn(ctx context.Context) *receipt {
	known, _ := ctx.Value(receiptKey{}).(*receipt)
	return known
}

func severalTransactions() error {
	return fault.New(fault.Conflict, CodeSeveralTransactions, "durable mutations must use one committing transaction without nested transactions")
}

func (r *receipt) claim(ctx context.Context, tx *Tx) error {
	if r == nil {
		return nil
	}
	if r.committed.Load() || r.active.Swap(true) {
		return severalTransactions()
	}
	inserted, err := Exec(ctx, tx, "INSERT IGNORE INTO mutation_receipts (id) VALUES (?)", r.id)
	if err == nil && inserted == 0 {
		err = fault.New(fault.Conflict, CodeAlreadyApplied, "the durable mutation has already been committed")
	}
	if err != nil {
		r.release()
	}
	return err
}

func (r *receipt) release() {
	if r != nil {
		r.active.Store(false)
	}
}

func (r *receipt) settle() {
	if r != nil {
		r.committed.Store(true)
	}
}

func (d *DB) Applied(ctx context.Context, id string) (bool, error) {
	found, err := First(ctx, d, Value[int], "SELECT 1 FROM mutation_receipts WHERE id = ?", id)
	return found != nil, err
}

func (d *DB) Finish(ctx context.Context) error {
	known := receiptIn(ctx)
	if known == nil || known.active.Load() || known.committed.Load() {
		return nil
	}
	return d.Transaction(ctx, func(context.Context, *Tx) error { return nil })
}
