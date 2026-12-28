package tenant

import (
	"context"
	"sync"
	"sync/atomic"

	"aphel/database"
	"aphel/fault"
)

type Tenant struct {
	ID     string
	Slug   string
	db     *database.DB
	locals sync.Map
	locked atomic.Bool
}

func New(id string, db *database.DB) *Tenant { return &Tenant{ID: id, db: db} }

type contextKey struct{}

func With(ctx context.Context, current *Tenant) context.Context {
	return context.WithValue(ctx, contextKey{}, current)
}

func From(ctx context.Context) (*Tenant, error) {
	current, ok := ctx.Value(contextKey{}).(*Tenant)
	if !ok {
		return nil, fault.New(fault.Internal, "", "no organization in this context")
	}
	return current, nil
}

func DB(ctx context.Context) (*database.DB, error) {
	current, err := From(ctx)
	if err != nil {
		return nil, err
	}
	if current.db == nil {
		return nil, fault.New(fault.Configuration, "", "DATABASE_URL is not configured")
	}
	return current.db, nil
}

type Local[T any] struct {
	create func() *T
}

func NewLocal[T any](create func() *T) *Local[T] { return &Local[T]{create: create} }

func (l *Local[T]) In(ctx context.Context) (*T, error) {
	current, err := From(ctx)
	if err != nil {
		return nil, err
	}
	if known, ok := current.locals.Load(l); ok {
		return known.(*T), nil
	}
	stored, _ := current.locals.LoadOrStore(l, l.create())
	return stored.(*T), nil
}

func (t *Tenant) ManagesPlugins() bool { return !t.locked.Load() }

func (t *Tenant) AllowPlugins(allowed bool) { t.locked.Store(!allowed) }
