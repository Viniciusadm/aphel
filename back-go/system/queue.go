package system

import (
	"context"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/tenant"
)

const longestError = 500

type Counts struct {
	Pending   int64 `json:"pending"`
	Scheduled int64 `json:"scheduled"`
	Running   int64 `json:"running"`
	Failed    int64 `json:"failed"`
}

func (c *Counts) add(other Counts) {
	c.Pending += other.Pending
	c.Scheduled += other.Scheduled
	c.Running += other.Running
	c.Failed += other.Failed
}

type QueueCounts struct {
	Queue string `json:"queue"`
	Counts
}

type KindCounts struct {
	Queue string `json:"queue"`
	Kind  string `json:"kind"`
	Counts
}

type QueueOverview struct {
	Counts
	OldestRunAt *string       `json:"oldest_pending_run_at"`
	OldestAge   *int64        `json:"oldest_pending_age_seconds"`
	Queues      []QueueCounts `json:"queues"`
	Kinds       []KindCounts  `json:"kinds"`
	GeneratedAt string        `json:"generated_at"`
}

type FailedJob struct {
	ID          string  `json:"id"`
	Queue       string  `json:"queue"`
	Kind        string  `json:"kind"`
	Attempts    int     `json:"attempts"`
	MaxAttempts int     `json:"max_attempts"`
	LastError   *string `json:"last_error"`
	FailedAt    string  `json:"failed_at"`
	CreatedAt   string  `json:"created_at"`

	failed time.Time
}

func jobCounts(ctx context.Context, db *database.DB, now time.Time) ([]KindCounts, error) {
	return database.All(ctx, db, func(row database.Row) (found KindCounts, err error) {
		return found, row.Scan(&found.Queue, &found.Kind, &found.Pending, &found.Scheduled, &found.Running, &found.Failed)
	}, "SELECT queue, kind, CAST(SUM(failed_at IS NULL AND locked_at IS NULL AND run_at <= ?) AS SIGNED), "+
		"CAST(SUM(failed_at IS NULL AND locked_at IS NULL AND run_at > ?) AS SIGNED), "+
		"CAST(SUM(failed_at IS NULL AND locked_at IS NOT NULL) AS SIGNED), CAST(SUM(failed_at IS NOT NULL) AS SIGNED) "+
		"FROM jobs WHERE finished_at IS NULL GROUP BY queue, kind ORDER BY queue, kind", now, now)
}

func byQueue(kinds []KindCounts) []QueueCounts {
	queues := []QueueCounts{}
	for _, one := range kinds {
		index := slices.IndexFunc(queues, func(known QueueCounts) bool { return known.Queue == one.Queue })
		if index < 0 {
			index = len(queues)
			queues = append(queues, QueueCounts{Queue: one.Queue})
		}
		queues[index].add(one.Counts)
	}
	slices.SortFunc(queues, func(left, right QueueCounts) int { return strings.Compare(left.Queue, right.Queue) })
	return queues
}

func Overview(ctx context.Context) (*QueueOverview, error) {
	db, err := administered(ctx)
	if err != nil {
		return nil, err
	}
	now := clock.Now()
	kinds, err := jobCounts(ctx, db, now)
	if err != nil {
		return nil, err
	}
	oldest, err := oldestReadyJob(ctx, db, now)
	if err != nil {
		return nil, err
	}
	found := &QueueOverview{OldestRunAt: preciseOrNull(oldest), Queues: byQueue(kinds), Kinds: append([]KindCounts{}, kinds...), GeneratedAt: precise(now)}
	for _, one := range kinds {
		found.add(one.Counts)
	}
	if oldest != nil {
		waited := Age(now, *oldest)
		found.OldestAge = &waited
	}
	return found, nil
}

func administered(ctx context.Context) (*database.DB, error) {
	if err := access.Require(ctx, access.SystemManage); err != nil {
		return nil, err
	}
	return tenant.DB(ctx)
}

const (
	failedColumns = "SELECT j.id, j.queue, j.kind, j.attempts, j.max_attempts, j.last_error, j.failed_at, j.created_at"
	failedFilter  = " FROM jobs j WHERE j.finished_at IS NULL AND j.failed_at IS NOT NULL"
)

func scanFailed(row database.Row) (found FailedJob, err error) {
	var created time.Time
	err = row.Scan(&found.ID, &found.Queue, &found.Kind, &found.Attempts, &found.MaxAttempts, &found.LastError, &found.failed, &created)
	found.LastError = shortened(found.LastError)
	found.FailedAt, found.CreatedAt = precise(found.failed), precise(created)
	return found, err
}

func shortened(problem *string) *string {
	if problem == nil {
		return nil
	}
	characters := []rune(*problem)
	if len(characters) <= longestError {
		return problem
	}
	short := string(characters[:longestError]) + "…"
	return &short
}

func failedJobs(ctx context.Context, kind string, page httpapi.Page) ([]FailedJob, int, error) {
	db, err := administered(ctx)
	if err != nil {
		return nil, 0, err
	}
	filter, arguments := failedFilter, []any(nil)
	if strings.TrimSpace(kind) != "" {
		filter, arguments = filter+" AND j.kind = ?", []any{kind}
	}
	total, err := database.First(ctx, db, database.Value[int], "SELECT COUNT(*)"+filter, arguments...)
	if err != nil {
		return nil, 0, err
	}
	found, err := database.All(ctx, db, scanFailed, failedColumns+filter+" ORDER BY j.failed_at DESC, j.id DESC LIMIT ? OFFSET ?",
		append(arguments, page.Size, page.Offset())...)
	return found, *total, err
}

func retryJob(ctx context.Context, id string) error {
	return settleFailed(ctx, id, "system.job_retried",
		"UPDATE jobs SET failed_at = NULL, attempts = 0, run_at = ?, locked_at = NULL, locked_by = NULL WHERE id = ? AND failed_at IS NOT NULL", clock.Now())
}

func discardJob(ctx context.Context, id string) error {
	return settleFailed(ctx, id, "system.job_discarded", "DELETE FROM jobs WHERE id = ? AND failed_at IS NOT NULL")
}

func settleFailed(ctx context.Context, written, action, statement string, arguments ...any) error {
	db, err := administered(ctx)
	if err != nil {
		return err
	}
	missing := fault.New(fault.NotFound, "job_not_found", "failed job was not found")
	id, valid := clock.ParseID(written)
	if !valid {
		return missing
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		job, err := database.First(ctx, tx, scanFailed, failedColumns+failedFilter+" AND j.id = ? FOR UPDATE OF j", id)
		if err != nil {
			return err
		}
		if job == nil {
			return missing
		}
		if _, err := database.Exec(ctx, tx, statement, append(arguments, id)...); err != nil {
			return err
		}
		return audit(ctx, tx, action, job)
	})
}

func audit(ctx context.Context, tx *database.Tx, action string, job *FailedJob) error {
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	metadata, err := database.JSON(map[string]any{"kind": job.Kind, "queue": job.Queue, "attempts": job.Attempts, "failed_at": clock.Offset(job.failed)})
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, tx, "INSERT INTO system_audit_logs (id, action, actor_user_id, subject_type, subject_id, metadata, ip, occurred_at) VALUES (?, ?, ?, 'job', ?, ?, ?, ?)",
		clock.NewID(), action, scope.UserID, job.ID, metadata, change.From(ctx).IP, clock.Now())
	return err
}
