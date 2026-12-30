package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/tenant"
)

const (
	lockGrace         = time.Minute
	longestIdle       = 5 * time.Second
	helperIdle        = 30 * time.Second
	recoverEvery      = time.Minute
	retryBase         = 10 * time.Second
	retryMost         = time.Hour
	longestError      = 2000
	conflictAttempts  = 5
	conflictWait      = 20 * time.Millisecond
	lostLock          = "the worker holding this job stopped before finishing it (lock expired)"
	stopLockAndUnique = "locked_at = NULL, locked_by = NULL, unique_key = NULL"
)

type Handler func(ctx context.Context, job Reserved) error

type Reserved struct {
	ID          string
	Queue       string
	Kind        string
	Payload     json.RawMessage
	Attempt     int
	MaxAttempts int
}

func (r Reserved) Read(target any) error {
	if err := json.Unmarshal(r.Payload, target); err != nil {
		return fault.Newf(fault.Validation, "", "invalid payload of job %s: %v", r.Kind, err)
	}
	return nil
}

type Worker struct {
	Handlers    map[string]Handler
	Schedules   []Schedule
	Allowed     func(ctx context.Context, kind string) bool
	Concurrency int
	Poll        time.Duration
	Timeout     time.Duration
	TickEvery   time.Duration
	Beside      func(ctx context.Context, worker string)
	Slots       chan struct{}

	name string
}

func (w *Worker) Run(ctx context.Context) error {
	id := clock.NewID()
	w.name = fmt.Sprintf("worker-%d-%s", os.Getpid(), id[len(id)-12:])
	if err := Ensure(ctx, w.Schedules); err != nil {
		return err
	}
	var running sync.WaitGroup
	for index := range max(w.Concurrency, 1) {
		running.Go(func() { w.process(ctx, index == 0) })
	}
	running.Go(func() { repeat(ctx, min(w.Timeout+lockGrace, recoverEvery), w.recoverLocks) })
	running.Go(func() {
		repeat(ctx, w.TickEvery, func(ctx context.Context) error { return tick(ctx, w.Allowed) })
	})
	if w.Beside != nil {
		running.Go(func() { w.Beside(ctx, w.name) })
	}
	slog.InfoContext(ctx, "job worker started", "worker", w.name, "handlers", len(w.Handlers))
	running.Wait()
	return nil
}

func repeat(ctx context.Context, interval time.Duration, work func(context.Context) error) {
	for ctx.Err() == nil {
		if err := work(ctx); err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "job maintenance failed", "error", err)
		}
		pause(ctx, interval, nil)
	}
}

func pause(ctx context.Context, interval time.Duration, woken <-chan struct{}) (early bool) {
	timer := time.NewTimer(interval)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-woken:
		return true
	case <-timer.C:
	}
	return false
}

func (w *Worker) process(ctx context.Context, polls bool) {
	waiting, err := signal.In(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "job worker could not start", "error", err)
		return
	}
	idle := w.Poll
	for ctx.Err() == nil {
		job, err := w.next(ctx)
		if job != nil {
			idle = w.Poll
		}
		if err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "job worker failed to process the queue", "error", err)
		}
		if err == nil && job != nil {
			continue
		}
		wait := idle
		if !polls {
			wait = helperIdle
		}
		if pause(ctx, wait, *waiting) {
			idle = w.Poll
		} else {
			idle = min(idle*2, max(w.Poll, longestIdle))
		}
	}
}

func (w *Worker) next(ctx context.Context) (*Reserved, error) {
	if w.Slots != nil {
		select {
		case w.Slots <- struct{}{}:
			defer func() { <-w.Slots }()
		case <-ctx.Done():
			return nil, nil
		}
	}
	job, err := w.reserve(ctx)
	if err != nil || job == nil {
		return nil, err
	}
	Wake(ctx)
	return job, w.execute(context.WithoutCancel(ctx), *job)
}

func (w *Worker) reserve(ctx context.Context) (job *Reserved, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		job, err = database.First(ctx, tx, func(row database.Row) (found Reserved, err error) {
			err = row.Scan(&found.ID, &found.Queue, &found.Kind, &found.Payload, &found.Attempt, &found.MaxAttempts)
			found.Attempt++
			return found, err
		}, "SELECT id, queue, kind, payload, attempts, max_attempts FROM jobs WHERE finished_at IS NULL AND failed_at IS NULL AND locked_at IS NULL "+
			"AND run_at <= UTC_TIMESTAMP(6) ORDER BY run_at, id LIMIT 1 FOR UPDATE SKIP LOCKED")
		if err != nil || job == nil {
			return err
		}
		_, err = database.Exec(ctx, tx, "UPDATE jobs SET locked_at = UTC_TIMESTAMP(6), locked_by = ?, attempts = attempts + 1 WHERE id = ?", w.name, job.ID)
		return err
	})
	return job, err
}

func (w *Worker) execute(ctx context.Context, job Reserved) error {
	err := w.invoke(ctx, job)
	if err == nil {
		return w.finish(ctx, job, "finished_at = UTC_TIMESTAMP(6), "+stopLockAndUnique)
	}
	problem := []rune(err.Error())
	if len(problem) > longestError {
		problem = append(problem[:longestError-1], '…')
	}
	if job.Attempt >= job.MaxAttempts {
		slog.ErrorContext(ctx, "job failed permanently", "job", job.ID, "kind", job.Kind, "attempt", job.Attempt, "error", err)
		return w.finish(ctx, job, "failed_at = UTC_TIMESTAMP(6), "+stopLockAndUnique+", last_error = ?", string(problem))
	}
	delay := min(retryBase<<min(job.Attempt-1, 31), retryMost)
	slog.WarnContext(ctx, "job failed and will be retried", "job", job.ID, "kind", job.Kind, "attempt", job.Attempt, "retry_in", delay, "error", err)
	return w.finish(ctx, job, "run_at = UTC_TIMESTAMP(6) + INTERVAL ? MICROSECOND, locked_at = NULL, locked_by = NULL, last_error = ?", delay.Microseconds(), string(problem))
}

func (w *Worker) invoke(ctx context.Context, job Reserved) error {
	handler, ok := w.Handlers[job.Kind]
	if !ok {
		return fault.Newf(fault.Internal, "", "no job handler is registered for kind %s", job.Kind)
	}
	ctx, cancel := context.WithTimeout(access.With(ctx, access.System()), w.Timeout)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		defer func() {
			if cause := recover(); cause != nil {
				done <- fault.Newf(fault.Internal, "", "job handler panicked: %v", cause)
			}
		}()
		done <- handler(ctx, job)
	}()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return fault.Newf(fault.Internal, "", "job timed out after %d ms", w.Timeout.Milliseconds())
	}
}

func (w *Worker) finish(ctx context.Context, job Reserved, change string, arguments ...any) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	arguments = append(arguments, job.ID, w.name)
	for attempt := 1; ; attempt++ {
		updated, err := database.Exec(ctx, db, "UPDATE jobs SET "+change+" WHERE id = ? AND locked_by = ?", arguments...)
		if attempt < conflictAttempts && database.Deadlocked(err) {
			time.Sleep(conflictWait * time.Duration(attempt))
			continue
		}
		if err == nil && updated == 0 {
			slog.WarnContext(ctx, "job finished after its lock was lost", "job", job.ID, "kind", job.Kind)
		}
		return err
	}
}

func (w *Worker) recoverLocks(ctx context.Context) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	expired := "last_error = ? WHERE finished_at IS NULL AND failed_at IS NULL AND locked_at IS NOT NULL AND locked_at < UTC_TIMESTAMP(6) - INTERVAL ? MICROSECOND AND attempts "
	oldest := (w.Timeout + lockGrace).Microseconds()
	failed, err := database.Exec(ctx, db, "UPDATE jobs SET failed_at = UTC_TIMESTAMP(6), "+stopLockAndUnique+", "+expired+">= max_attempts", lostLock, oldest)
	if err != nil {
		return err
	}
	released, err := database.Exec(ctx, db, "UPDATE jobs SET run_at = UTC_TIMESTAMP(6), locked_at = NULL, locked_by = NULL, "+expired+"< max_attempts", lostLock, oldest)
	if failed+released > 0 {
		slog.WarnContext(ctx, "recovered jobs with expired locks", "released", released, "failed", failed)
	}
	return err
}
