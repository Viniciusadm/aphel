package jobs

import (
	"context"
	"log/slog"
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

func insert(ctx context.Context, q database.Querier, job Job) (bool, error) {
	if job.Queue == "" {
		job.Queue = defaultQueue
	}
	if job.MaxAttempts == 0 {
		job.MaxAttempts = defaultAttempts
	}
	if job.Payload == nil {
		job.Payload = struct{}{}
	}
	if err := job.validate(); err != nil {
		return false, err
	}
	payload, err := database.JSON(job.Payload)
	if err != nil {
		return false, err
	}
	var key *string
	if job.UniqueKey != "" {
		key = &job.UniqueKey
	}
	_, err = database.Exec(ctx, q,
		"INSERT INTO jobs (id, queue, kind, payload, max_attempts, run_at, unique_key) VALUES (?, ?, ?, ?, ?, COALESCE(?, UTC_TIMESTAMP(6)), ?)",
		clock.NewID(), job.Queue, job.Kind, payload, job.MaxAttempts, job.RunAt, key)
	if key != nil && database.Duplicated(err) {
		return false, nil
	}
	return err == nil, err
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
