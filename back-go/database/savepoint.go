package database

import (
	"context"
	"maps"
	"strconv"
)

const savepoint = "attempt"

type Revertible interface{ Mark() (revert func()) }

func (t *Tx) Attempt(ctx context.Context, work func() error) (refused, failed error) {
	t.attempts++
	name := savepoint + strconv.Itoa(t.attempts)
	if _, err := Exec(ctx, t, "SAVEPOINT "+name); err != nil {
		return nil, err
	}
	before, checks, steps := maps.Clone(t.attached), len(t.beforeCommit), len(t.afterCommit)
	var reverts []func()
	for _, value := range before {
		if known, ok := value.(Revertible); ok {
			reverts = append(reverts, known.Mark())
		}
	}
	refused = work()
	if refused == nil {
		return nil, nil
	}
	if _, err := Exec(ctx, t, "ROLLBACK TO SAVEPOINT "+name); err != nil {
		return refused, err
	}
	t.attached, t.beforeCommit, t.afterCommit = before, t.beforeCommit[:checks], t.afterCommit[:steps]
	for _, revert := range reverts {
		revert()
	}
	return refused, nil
}
