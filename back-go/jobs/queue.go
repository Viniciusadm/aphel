package jobs

import (
	"cmp"
	"context"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/tenant"
)

const (
	DispatchKind = "outbox.dispatch"

	defaultQueue    = "default"
	defaultAttempts = 5
	longestQueue    = 64
	longestKind     = 150
	longestKey      = 191
	mostAtOnce      = 200

	insertion = "INSERT INTO jobs (id, queue, kind, payload, max_attempts, run_at, unique_key) VALUES "
	places    = "(?, ?, ?, ?, ?, COALESCE(?, UTC_TIMESTAMP(6)), ?)"
)

type Job struct {
	Queue       string
	Kind        string
	Payload     any
	MaxAttempts int
	RunAt       *time.Time
	UniqueKey   string
}

func Enqueue(ctx context.Context, tx *database.Tx, job Job) (bool, error) {
	added, err := insert(ctx, tx, job)
	if added {
		tx.AfterCommit(Wake)
	}
	return added, err
}

func EnqueueNow(ctx context.Context, job Job) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	added, err := insert(ctx, db, job)
	if added {
		Wake(ctx)
	}
	return added, err
}

func EnqueueAll(ctx context.Context, tx *database.Tx, wanted []Job) error {
	for some := range slices.Chunk(wanted, mostAtOnce) {
		statement := database.NewStatement(insertion)
		for index, job := range some {
			row, err := job.row()
			if err != nil {
				return err
			}
			if index > 0 {
				statement.Add(", ")
			}
			statement.Add(places, row...)
		}
		if _, err := database.Run(ctx, tx, statement.Add(" ON DUPLICATE KEY UPDATE id = jobs.id")); err != nil {
			return err
		}
	}
	if len(wanted) > 0 {
		tx.AfterCommit(Wake)
	}
	return nil
}

func insert(ctx context.Context, q database.Querier, job Job) (bool, error) {
	row, err := job.row()
	if err != nil {
		return false, err
	}
	_, err = database.Exec(ctx, q, insertion+places, row...)
	if job.UniqueKey != "" && database.Duplicated(err) {
		return false, nil
	}
	return err == nil, err
}

func (j Job) row() ([]any, error) {
	j.Queue, j.MaxAttempts = cmp.Or(j.Queue, defaultQueue), cmp.Or(j.MaxAttempts, defaultAttempts)
	if j.Payload == nil {
		j.Payload = struct{}{}
	}
	if err := j.validate(); err != nil {
		return nil, err
	}
	payload, err := database.JSON(j.Payload)
	if err != nil {
		return nil, err
	}
	var key *string
	if j.UniqueKey != "" {
		key = &j.UniqueKey
	}
	return []any{clock.NewID(), j.Queue, j.Kind, payload, j.MaxAttempts, j.RunAt, key}, nil
}

func (j Job) validate() error {
	for _, limit := range []struct {
		name, value string
		longest     int
		required    bool
	}{
		{"job queue", j.Queue, longestQueue, true},
		{"job kind", j.Kind, longestKind, true},
		{"job unique key", j.UniqueKey, longestKey, j.UniqueKey != ""},
	} {
		if limit.required && (strings.TrimSpace(limit.value) == "" || len(limit.value) > limit.longest) {
			return fault.Newf(fault.Validation, "", "%s must have between 1 and %d characters", limit.name, limit.longest)
		}
	}
	return nil
}

var lastDispatch = tenant.NewLocal(func() *atomic.Int64 { return &atomic.Int64{} })

func RequestDispatch(ctx context.Context) {
	last, err := lastDispatch.In(ctx)
	if err != nil {
		slog.WarnContext(ctx, "could not request an outbox dispatch", "error", err)
		return
	}
	second := time.Now().Unix()
	previous := last.Load()
	if previous >= second || !last.CompareAndSwap(previous, second) {
		return
	}
	_, err = EnqueueNow(ctx, Job{
		Kind:        DispatchKind,
		MaxAttempts: 1,
		UniqueKey:   DispatchKind + ":requested:" + strconv.FormatInt(second, 10),
	})
	if err != nil {
		slog.WarnContext(ctx, "could not request an outbox dispatch", "error", err)
	}
}

var signal = tenant.NewLocal(func() *chan struct{} {
	created := make(chan struct{}, 1)
	return &created
})

func Wake(ctx context.Context) {
	waiting, err := signal.In(ctx)
	if err != nil {
		return
	}
	select {
	case *waiting <- struct{}{}:
	default:
	}
}
