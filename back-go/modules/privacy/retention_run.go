package privacy

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/files"
	"aphel/jobs"
	"aphel/record"
	"aphel/records"
)

const (
	retentionKind    = "privacy.retention"
	retentionRunKind = "privacy.retention.run"
	sweepKind        = "privacy.retention.sweep"

	runCompleted = "retention_run.completed"
	runFailed    = "retention_run.failed"

	recordsAtOnce = 200
	logsAtOnce    = 5_000

	exportsLast     = 30
	betweenRuns     = 20 * time.Hour
	staleAfter      = 30 * time.Minute
	abandonedAfter  = 24 * time.Hour
	runFailure      = "the retention run could not be completed"
	policyIsDeleted = "the policy was deleted"
)

type trigger string

const (
	bySchedule trigger = "schedule"
	byHand     trigger = "manual"
)

type runStatus string

const (
	runQueued  runStatus = "queued"
	runRunning runStatus = "running"
	runDone    runStatus = "completed"
	runBroken  runStatus = "failed"
)

type retentionRun struct {
	ID              string        `db:"id,key"`
	PolicyID        *string       `db:"policy_id,fixed"`
	PolicyName      string        `db:"policy_name,fixed"`
	Action          action        `db:"action,fixed"`
	RecordType      *string       `db:"record_type,fixed"`
	ThresholdDays   uint32        `db:"threshold_days,fixed"`
	Trigger         trigger       `db:"trigger_kind,fixed"`
	Status          runStatus     `db:"status"`
	Affected        int64         `db:"affected"`
	FilesRemoved    int64         `db:"files_removed"`
	Errors          int64         `db:"errors"`
	ErrorMessage    *string       `db:"error_message"`
	RequestedBy     *string       `db:"requested_by,fixed"`
	RequestedByName *string       `db:"requested_by_name" read:"(SELECT display_name FROM users WHERE users.id = retention_runs.requested_by)"`
	CreatedAt       clock.Moment  `db:"created_at,fixed"`
	StartedAt       *clock.Moment `db:"started_at"`
	HeartbeatAt     *clock.Moment `db:"heartbeat_at"`
	FinishedAt      *clock.Moment `db:"finished_at"`
}

type shownRun struct {
	ID            string        `json:"id"`
	PolicyID      *string       `json:"policy_id"`
	PolicyName    string        `json:"policy_name"`
	Action        action        `json:"action"`
	RecordType    *string       `json:"record_type"`
	ThresholdDays uint32        `json:"threshold_days"`
	Trigger       trigger       `json:"trigger"`
	Status        runStatus     `json:"status"`
	Affected      int64         `json:"affected"`
	FilesRemoved  int64         `json:"files_removed"`
	Errors        int64         `json:"errors"`
	ErrorMessage  *string       `json:"error_message"`
	RequestedBy   *user         `json:"requested_by"`
	CreatedAt     clock.Moment  `json:"created_at"`
	StartedAt     *clock.Moment `json:"started_at"`
	FinishedAt    *clock.Moment `json:"finished_at"`
}

type retentionJob struct {
	RunID string `json:"run_id"`
}

func (p *policy) newRun(started trigger, requester *string, now time.Time) *retentionRun {
	return &retentionRun{
		ID: clock.NewID(), PolicyID: &p.ID, PolicyName: p.Name, Action: p.Action, RecordType: p.RecordType, ThresholdDays: p.ThresholdDays,
		Trigger: started, Status: runQueued, RequestedBy: requester, CreatedAt: clock.Moment{Time: now},
	}
}

func (r *retentionRun) ref() *change.Ref { return &change.Ref{Type: runType, ID: r.ID} }

func (r *retentionRun) finished() bool { return r.Status == runDone || r.Status == runBroken }

func (r *retentionRun) job() jobs.Job {
	return jobs.Job{Kind: retentionRunKind, Payload: retentionJob{r.ID}, MaxAttempts: 2, UniqueKey: "retention_run:" + r.ID}
}

func (r *retentionRun) shown() shownRun {
	return shownRun{
		ID: r.ID, PolicyID: r.PolicyID, PolicyName: r.PolicyName, Action: r.Action, RecordType: r.RecordType, ThresholdDays: r.ThresholdDays,
		Trigger: r.Trigger, Status: r.Status, Affected: r.Affected, FilesRemoved: r.FilesRemoved, Errors: r.Errors, ErrorMessage: r.ErrorMessage,
		RequestedBy: userOf(r.RequestedBy, r.RequestedByName), CreatedAt: r.CreatedAt, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt,
	}
}

func runRetention(ctx context.Context, reserved jobs.Reserved) error {
	var job retentionJob
	if err := reserved.Read(&job); err != nil {
		return err
	}
	ctx = bySystem(ctx)
	run, err := findRun(ctx, job.RunID)
	if err != nil || run == nil || run.finished() {
		return err
	}
	if err = run.start(ctx); err != nil && reserved.Attempt >= reserved.MaxAttempts {
		if failure := failRun(ctx, job.RunID); failure != nil {
			slog.ErrorContext(ctx, "failed to mark the retention run as failed", "run_id", job.RunID, "error", failure)
		}
	}
	return err
}

func failRun(ctx context.Context, id string) error {
	run, err := findRun(ctx, id)
	if err != nil || run == nil || run.finished() {
		return err
	}
	return run.finish(ctx, nil, runFailure)
}

func (r *retentionRun) start(ctx context.Context) error {
	var found *policy
	var err error
	if r.PolicyID != nil {
		if found, err = findPolicy(ctx, *r.PolicyID); err != nil {
			return err
		}
	}
	if found == nil {
		return r.finish(ctx, nil, policyIsDeleted)
	}
	now := clock.Now()
	if r.Status = runRunning; r.StartedAt == nil {
		r.StartedAt = &clock.Moment{Time: now}
	}
	if err := r.checkpoint(ctx); err != nil {
		return err
	}
	failure := ""
	if err := r.apply(ctx, found, found.threshold(now)); err != nil {
		slog.ErrorContext(ctx, "retention policy execution failed", "run_id", r.ID, "error", err)
		failure = runFailure
	}
	return r.finish(ctx, found, failure)
}

func (r *retentionRun) checkpoint(ctx context.Context) error {
	return transaction(ctx, func(ctx context.Context, tx *database.Tx) error { return r.save(ctx, tx) })
}

func (r *retentionRun) save(ctx context.Context, tx *database.Tx) error {
	r.HeartbeatAt = &clock.Moment{Time: clock.Now()}
	return runs.Update(ctx, tx, r)
}

func (r *retentionRun) apply(ctx context.Context, found *policy, threshold time.Time) error {
	switch found.Action {
	case archiveInactive, purgeArchived:
		entity, err := found.entity(ctx)
		if err != nil {
			return err
		}
		if entity == nil {
			return errors.New("policy without record type")
		}
		return r.applyToRecords(ctx, entity, threshold)
	case purgeOrphanFiles:
		return r.purgeFiles(ctx, threshold)
	}
	for {
		removed, err := purgeLogs(ctx, found.Action, threshold)
		if err != nil {
			return err
		}
		r.Affected += removed
		if err := r.checkpoint(ctx); err != nil || removed < logsAtOnce {
			return err
		}
	}
}

func (r *retentionRun) applyToRecords(ctx context.Context, entity *record.Entity, threshold time.Time) error {
	process := r.archive
	if r.Action == purgeArchived {
		process = r.purge
	}
	for {
		ids, err := candidates(ctx, r.Action, entity, threshold)
		if err != nil {
			return err
		}
		progressed := false
		for _, id := range ids {
			removed, err := process(ctx, entity, id)
			switch {
			case errors.Is(err, errUntouched):
			case err != nil:
				slog.WarnContext(ctx, "a record could not be processed by a retention policy", "record_type", entity.Type, "record_id", id, "error", err)
				r.Errors++
			default:
				r.Affected++
				r.FilesRemoved += int64(removed)
				progressed = true
			}
		}
		if err := r.checkpoint(ctx); err != nil || len(ids) < recordsAtOnce || !progressed {
			return err
		}
	}
}

func (r *retentionRun) origin(sent map[string]any) map[string]any {
	sent["retention_run_id"], sent["retention_policy_id"] = r.ID, r.PolicyID
	return sent
}

func (r *retentionRun) archive(ctx context.Context, entity *record.Entity, id string) (int, error) {
	inspected, err := records.Inspect(ctx, entity, id)
	if err != nil {
		return 0, err
	}
	title := ""
	if inspected != nil {
		title = titleOf(entity, inspected)
	}
	now, subject := clock.Now(), entity.Ref(id)
	return 0, transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		archived, err := records.MarkArchived(ctx, tx, entity, id, now)
		if err != nil {
			return err
		}
		if !archived {
			return errUntouched
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: &subject, Type: entity.Type + ".archived", Payload: r.origin(map[string]any{"name": title}), Changes: []change.Field{{Field: "archived_at", New: clock.Offset(now)}},
		})
	})
}

func (r *retentionRun) purge(ctx context.Context, entity *record.Entity, id string) (int, error) {
	if !retainable(entity) {
		return 0, errUntouched
	}
	done, subject := &erased{}, entity.Ref(id)
	err := transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := purge(ctx, tx, entity, subject, done); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: &subject, Type: entity.Type + ".purged", Payload: r.origin(map[string]any{}), Changes: []change.Field{change.Redacted("record")},
		})
	})
	return done.files, err
}

func (r *retentionRun) purgeFiles(ctx context.Context, threshold time.Time) error {
	for {
		orphans, err := orphanFiles(ctx, threshold)
		if err != nil || len(orphans) == 0 {
			return err
		}
		if err := transaction(ctx, func(ctx context.Context, tx *database.Tx) error { return deleteFiles(ctx, tx, orphans) }); err != nil {
			return err
		}
		removed, err := removeFiles(ctx, orphans)
		if err != nil {
			return err
		}
		r.Affected += int64(len(orphans))
		r.FilesRemoved += int64(removed)
		if err := r.checkpoint(ctx); err != nil || len(orphans) < recordsAtOnce {
			return err
		}
	}
}

func (r *retentionRun) finish(ctx context.Context, found *policy, failure string) error {
	now, event := clock.Moment{Time: clock.Now()}, runCompleted
	r.Status, r.FinishedAt, r.ErrorMessage = runDone, &now, nil
	switch {
	case failure != "":
		r.Status, r.ErrorMessage, event = runBroken, &failure, runFailed
	case r.Errors > 0:
		message := fmt.Sprintf("%d items could not be processed", r.Errors)
		r.ErrorMessage = &message
	}
	return transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := r.save(ctx, tx); err != nil {
			return err
		}
		if found != nil {
			if err := found.markRun(ctx, tx, now.Time); err != nil {
				return err
			}
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: r.ref(), Type: event,
			Payload: map[string]any{
				"run_id": r.ID, "policy_id": r.PolicyID, "action": r.Action, "record_type": r.RecordType, "trigger": r.Trigger,
				"affected": r.Affected, "files_removed": r.FilesRemoved, "errors": r.Errors, "requested_by": r.RequestedBy,
			},
			Changes: []change.Field{{Field: "status", New: r.Status}, {Field: "affected", New: r.Affected}, {Field: "files_removed", New: r.FilesRemoved}, {Field: "errors", New: r.Errors}},
		})
	})
}

func runScheduled(ctx context.Context, _ jobs.Reserved) error {
	ctx = bySystem(ctx)
	known, err := everyPolicy(ctx)
	if err != nil {
		return err
	}
	now, started := clock.Now(), 0
	for index := range known {
		one := &known[index]
		if !one.Enabled || one.LastRunAt != nil && now.Sub(one.LastRunAt.Time) < betweenRuns {
			continue
		}
		busy, err := unfinished(ctx, one.ID)
		if err != nil {
			return err
		}
		if busy {
			continue
		}
		run := one.newRun(bySchedule, nil, now)
		err = transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
			if err := runs.Insert(ctx, tx, run); err != nil {
				return err
			}
			_, err := jobs.Enqueue(ctx, tx, run.job())
			return err
		})
		if err != nil {
			return err
		}
		started++
	}
	expired, err := expireExports(ctx)
	if err == nil {
		slog.InfoContext(ctx, "privacy retention finished", "runs", started, "expired_exports", expired)
	}
	return err
}

func sweepRuns(ctx context.Context, _ jobs.Reserved) error {
	ctx = bySystem(ctx)
	now := clock.Now()
	stale, err := staleRuns(ctx, now.Add(-staleAfter))
	if err != nil {
		return err
	}
	resumed, abandoned := 0, 0
	for index := range stale {
		run := &stale[index]
		if now.Sub(run.CreatedAt.Time) > abandonedAfter {
			if err := run.finish(ctx, nil, runFailure); err != nil {
				return err
			}
			abandoned++
			continue
		}
		err := transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
			if err := run.touch(ctx, tx); err != nil {
				return err
			}
			added, err := jobs.Enqueue(ctx, tx, run.job())
			if added {
				resumed++
			}
			return err
		})
		if err != nil {
			return err
		}
	}
	if resumed+abandoned > 0 {
		slog.WarnContext(ctx, "stale retention runs recovered", "resumed", resumed, "abandoned", abandoned)
	}
	return nil
}

func expireExports(ctx context.Context) (int, error) {
	before, expired := clock.Now().AddDate(0, 0, -exportsLast), 0
	for {
		batch, err := finishedExports(ctx, before)
		if err != nil {
			return expired, err
		}
		for index := range batch {
			one := &batch[index]
			file, err := files.Find(ctx, *one.FileID)
			if err != nil && fault.From(err).Kind != fault.NotFound {
				return expired, err
			}
			var gone []*files.File
			if file != nil {
				gone = append(gone, file)
			}
			err = transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
				if err := deleteFiles(ctx, tx, gone); err != nil {
					return err
				}
				return change.Record(ctx, tx, change.Mutation{
					Record: one.ref(), Type: exportExpired, Payload: map[string]any{"request_id": one.ID}, Changes: []change.Field{{Field: "file_id", Old: *one.FileID}},
				})
			})
			if err != nil {
				return expired, err
			}
			if _, err := removeFiles(ctx, gone); err != nil {
				return expired, err
			}
			expired++
		}
		if len(batch) < recordsAtOnce {
			return expired, nil
		}
	}
}
