package crud

import (
	"context"
	"slices"
	"strings"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/table"
	"aphel/tenant"
)

const CodeVersionConflict = "version_conflict"

type Resource[T any] struct {
	Table   *table.Table[T]
	Type    string
	Event   string
	Payload func(*T) any
	Save    func(ctx context.Context, tx *database.Tx, row *T) error
}

type Step func(ctx context.Context, tx *database.Tx) ([]change.Field, error)

func (r *Resource[T]) Create(ctx context.Context, row *T, steps ...Step) error {
	r.Table.Touch(row, clock.Now(), true)
	return r.run(ctx, "created", row, r.Table.Changes(nil, row), steps, r.saved(r.Table.Insert))
}

func (r *Resource[T]) CreateIn(ctx context.Context, tx *database.Tx, row *T, at time.Time, steps ...Step) error {
	r.Table.Touch(row, at, true)
	return r.within(ctx, tx, "created", row, r.Table.Changes(nil, row), steps, r.saved(r.Table.Insert))
}

func (r *Resource[T]) Update(ctx context.Context, before, after *T, steps ...Step) error {
	r.Table.Touch(after, clock.Now(), false)
	return r.run(ctx, "updated", after, r.Table.Changes(before, after), steps, r.saved(r.Table.Update))
}

func (r *Resource[T]) Delete(ctx context.Context, row *T, steps ...Step) error {
	return r.run(ctx, "deleted", row, r.Table.Changes(row, nil), steps, r.remove)
}

type writer[T any] func(context.Context, *database.Tx, *T) error

func (r *Resource[T]) saved(write func(context.Context, database.Querier, *T) error) writer[T] {
	return func(ctx context.Context, tx *database.Tx, row *T) error {
		if err := write(ctx, tx, row); err != nil || r.Save == nil {
			return err
		}
		return r.Save(ctx, tx, row)
	}
}

func (r *Resource[T]) remove(ctx context.Context, tx *database.Tx, row *T) error {
	return r.Table.Delete(ctx, tx, row)
}

func (r *Resource[T]) Act(ctx context.Context, verb string, row *T, changes []change.Field, write func(context.Context, database.Querier, *T) error) error {
	return r.run(ctx, verb, row, changes, nil, func(ctx context.Context, tx *database.Tx, row *T) error { return write(ctx, tx, row) })
}

func (r *Resource[T]) run(ctx context.Context, verb string, row *T, changes []change.Field, steps []Step,
	write writer[T]) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		return r.within(ctx, tx, verb, row, changes, steps, write)
	})
}

func (r *Resource[T]) within(ctx context.Context, tx *database.Tx, verb string, row *T, changes []change.Field, steps []Step, write writer[T]) error {
	recorded := slices.Clone(changes)
	for _, step := range steps {
		added, err := step(ctx, tx)
		if err != nil {
			return err
		}
		recorded = append(recorded, added...)
	}
	if err := write(ctx, tx, row); err != nil {
		return err
	}
	slices.SortStableFunc(recorded, func(left, right change.Field) int { return strings.Compare(left.Field, right.Field) })
	return change.Record(ctx, tx, change.Mutation{
		Record:  &change.Ref{Type: r.Type, ID: r.Table.Key(row)},
		Type:    r.Event + "." + verb,
		Payload: r.Payload(row),
		Changes: recorded,
	})
}

func (r *Resource[T]) CheckVersion(expected *time.Time, row *T) error {
	return CheckVersion(expected, r.Table.Version(row))
}

func CheckVersion(expected *time.Time, current time.Time) error {
	if expected == nil {
		return nil
	}
	precision := time.Second
	if expected.Nanosecond() != 0 {
		precision = time.Microsecond
		if expected.Nanosecond()%int(time.Millisecond) == 0 {
			precision = time.Millisecond
		}
	}
	if current.Truncate(precision).Equal(expected.Truncate(precision)) {
		return nil
	}
	return fault.New(fault.Conflict, CodeVersionConflict, "the resource changed since it was read; reload it and apply the change again")
}
