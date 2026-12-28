package bulk_actions

import (
	"context"
	"log/slog"
	"slices"
	"strings"

	"aphel/access"
	"aphel/authority"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/jobs"
	"aphel/module"
	"aphel/record"
	"aphel/tenant"
	"aphel/text"
)

type runJob struct {
	OperationID string  `json:"operation_id"`
	RequestedBy string  `json:"requested_by"`
	TokenID     *string `json:"api_token_id"`
}

func missing() error {
	return fault.New(fault.NotFound, codeNotFound, "bulk operation was not found")
}

func moment() clock.Moment { return clock.Moment{Time: clock.Now()} }

func start(ctx context.Context, sent startRequest) (*operation, error) {
	picked, err := sent.Selection.selection()
	if err != nil {
		return nil, err
	}
	entity, err := supported(ctx, sent.RecordType)
	if err != nil {
		return nil, err
	}
	if err := sent.Action.prepare(ctx, entity); err != nil {
		return nil, err
	}
	total, err := picked.prepare(ctx, entity)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	at := moment()
	added := &operation{
		ID: clock.NewID(), RecordType: entity.Type, Kind: sent.Action.Kind, Action: sent.Action, Selection: picked,
		Status: running, Total: total, RequestedBy: scope.UserID, CreatedAt: at, UpdatedAt: at,
	}
	background := total > mostInline
	if background {
		added.Status = queued
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	err = db.Transaction(ctx, func(tx *database.Tx) error {
		if err := operations.Insert(ctx, tx, added); err != nil {
			return err
		}
		if err := change.Audit(ctx, tx, change.Mutation{Record: added.ref(), Type: eventRequested, Changes: []change.Field{
			{Field: "record_type", New: added.RecordType}, {Field: "action", New: sent.Action}, {Field: "total", New: total},
		}}); err != nil || !background {
			return err
		}
		job := runJob{OperationID: added.ID, RequestedBy: scope.UserID}
		if scope.Token != nil {
			job.TokenID = &scope.Token.ID
		}
		_, err := jobs.Enqueue(ctx, tx, jobs.Job{Kind: runKind, Payload: job, UniqueKey: "bulk:" + added.ID})
		return err
	})
	if err != nil || background {
		return added, err
	}
	ctx = withoutAddress(ctx)
	if err := added.process(ctx, entity, false); err != nil {
		reason := text.Cut(err.Error(), longestReason)
		added.Status, added.FailureReason = failed, &reason
		if failure := added.finish(ctx, eventFailed, false); failure != nil {
			slog.ErrorContext(ctx, "inline bulk operation could not be marked as failed", "operation_id", added.ID, "error", failure)
		}
		return nil, err
	}
	return added, nil
}

func withoutAddress(ctx context.Context) context.Context {
	known := change.From(ctx)
	known.IP = nil
	return change.With(ctx, known)
}

func (o *operation) process(ctx context.Context, entity *record.Entity, background bool) error {
	var done []string
	if background {
		var err error
		if done, err = o.processed(ctx); err != nil {
			return err
		}
	}
	for _, id := range o.Selection.IDs {
		if slices.Contains(done, id) {
			continue
		}
		failure := o.Action.apply(ctx, entity, id)
		result := outcomeOf(id, failure)
		switch result.Outcome {
		case succeededItem:
			o.Succeeded++
		case skippedItem:
			o.Skipped++
		default:
			slog.WarnContext(ctx, "bulk action failed for a record", "operation_id", o.ID, "record_id", id, "error", failure)
			o.Failed++
		}
		o.Processed++
		o.UpdatedAt = moment()
		if err := o.keep(ctx, &result, background); err != nil {
			return err
		}
	}
	o.Status = completed
	return o.finish(ctx, eventCompleted, background)
}

func (o *operation) finish(ctx context.Context, event string, background bool) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	at := moment()
	o.FinishedAt, o.UpdatedAt = &at, at
	return db.Transaction(change.By(ctx, change.Actor{Kind: "system"}), func(tx *database.Tx) error {
		ctx := change.By(ctx, change.Actor{Kind: "system"})
		if err := operations.Update(ctx, tx, o); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: o.ref(), Type: event,
			Payload: map[string]any{
				"operation_id": o.ID, "requested_by": o.RequestedBy, "record_type": o.RecordType, "action": o.Kind, "total": o.Total,
				"succeeded": o.Succeeded, "skipped": o.Skipped, "failed": o.Failed, "background": background,
			},
			Changes: []change.Field{
				{Field: "status", New: o.Status}, {Field: "succeeded", New: o.Succeeded}, {Field: "skipped", New: o.Skipped},
				{Field: "failed", New: o.Failed}, {Field: "failure_reason", New: o.FailureReason},
			},
		})
	})
}

func load(ctx context.Context, written string) (*operation, error) {
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return nil, missing()
	}
	found, err := find(ctx, id)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if found == nil || found.RequestedBy != scope.UserID {
		return nil, missing()
	}
	return found, nil
}

func run(ctx context.Context, reserved jobs.Reserved) error {
	var job runJob
	if err := reserved.Read(&job); err != nil {
		return err
	}
	ctx = access.With(ctx, access.System())
	err := job.run(ctx)
	if err != nil && reserved.Attempt >= reserved.MaxAttempts {
		if failure := job.fail(ctx, genericFailure); failure != nil {
			slog.ErrorContext(ctx, "failed to mark the bulk operation as failed", "operation_id", job.OperationID, "error", failure)
		}
	}
	return err
}

func (j *runJob) run(ctx context.Context) error {
	scope, err := authority.Requester(ctx, j.RequestedBy, j.TokenID)
	if err != nil {
		return err
	}
	if scope == nil {
		return j.fail(ctx, "the requester is no longer an active member of the organization or the API token was revoked")
	}
	ctx = access.With(ctx, scope)
	found, err := find(ctx, j.OperationID)
	if err != nil || found == nil || found.finished() || found.RequestedBy != j.RequestedBy {
		return err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	entity, err := registry.Require(found.RecordType)
	if err != nil {
		return err
	}
	if picked := &found.Selection; picked.Query != nil {
		if err := picked.resolve(ctx, entity); err != nil {
			return err
		}
		found.Total = len(picked.IDs)
	}
	found.Status, found.UpdatedAt = running, moment()
	if err := found.save(ctx); err != nil {
		return err
	}
	return found.process(ctx, entity, true)
}

func (j *runJob) fail(ctx context.Context, reason string) error {
	found, err := find(ctx, j.OperationID)
	if err != nil || found == nil || found.finished() {
		return err
	}
	reason = text.Cut(reason, longestReason)
	found.Status, found.FailureReason = failed, &reason
	return found.finish(ctx, eventFailed, true)
}
