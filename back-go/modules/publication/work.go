package publication

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/approvals"
	"aphel/contracts/publication"
	"aphel/database"
	"aphel/jobs"
	"aphel/module"
	"aphel/tenant"
)

const (
	collectJob        = "publication.collect"
	approvalsConsumer = "publication.approvals"
	retained          = 90 * 24 * time.Hour
	retainedCount     = 50
	collectBatch      = 500
)

func activateLater(ctx context.Context, job jobs.Reserved) error {
	var input struct {
		RequestID string `json:"request_id"`
	}
	if json.Unmarshal(job.Payload, &input) != nil {
		return nil
	}
	id, ok := clock.ParseID(input.RequestID)
	if !ok {
		return nil
	}
	err := process(ctx, id, false)
	if err == nil || job.Attempt < job.MaxAttempts {
		return err
	}
	slog.ErrorContext(ctx, "publication failed after its last attempt", "request", id, "error", err)
	return settle(ctx, id, publication.Failed, reasonOf(err))
}

func collect(ctx context.Context, _ jobs.Reserved) error {
	ctx = moduleContext(ctx)
	old, err := oldRevisions(ctx, clock.Now().Add(-retained))
	if err != nil {
		return err
	}
	kept := map[change.Ref][]string{}
	var removed []string
	for _, found := range old {
		targets, known := kept[found.record]
		if !known {
			if targets, err = retainedTargets(ctx, found.record); err != nil {
				return err
			}
			kept[found.record] = targets
		}
		if !slices.Contains(targets, found.id) {
			removed = append(removed, found.id)
		}
	}
	if err := deleteRevisions(ctx, removed); err != nil || len(removed) == 0 {
		return err
	}
	slog.InfoContext(ctx, "old publication revisions collected", "removed", len(removed))
	return nil
}

func retainedTargets(ctx context.Context, of change.Ref) ([]string, error) {
	gate, found, err := module.Provider[approvals.Gate](ctx)
	if err != nil || !found {
		return nil, err
	}
	return gate.RetainedTargets(ctx, of, publication.ActivateMoment)
}

func consumeApproval(ctx context.Context, event change.Event) error {
	var decided struct {
		Moment   string `json:"moment"`
		TargetID string `json:"target_id"`
	}
	if json.Unmarshal(event.Payload, &decided) != nil || decided.Moment != publication.ActivateMoment || event.Record == nil {
		return nil
	}
	id, ok := clock.ParseID(decided.TargetID)
	if !ok {
		return nil
	}
	ctx = moduleContext(ctx)
	if event.Type == approvals.EventApproved {
		return release(ctx, *event.Record, id)
	}
	targets, err := retainedTargets(ctx, *event.Record)
	if err != nil || slices.Contains(targets, id) {
		return err
	}
	return refuse(ctx, event, id)
}

func release(ctx context.Context, of change.Ref, revisionID string) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		waiting, err := awaitingRequests(ctx, tx, of, revisionID)
		if err != nil {
			return err
		}
		now := clock.Now()
		for index := range waiting {
			found := &waiting[index]
			found.Status = publication.Ready
			if found.RunAt != nil && found.RunAt.After(now) {
				found.Status = publication.Scheduled
			}
			if err := requests.Update(ctx, tx, found); err != nil {
				return err
			}
			if err := enqueue(ctx, tx, found, now); err != nil {
				return err
			}
		}
		return nil
	})
}

func refuse(ctx context.Context, event change.Event, revisionID string) error {
	reason := codeApprovalWithdrawn
	if event.Type == approvals.EventRejected {
		reason = codeApprovalRejected
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	var waiting []request
	if err := db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		waiting, err = awaitingRequests(ctx, tx, *event.Record, revisionID)
		return err
	}); err != nil {
		return err
	}
	for index := range waiting {
		if err := settle(ctx, waiting[index].ID, publication.Blocked, reason); err != nil {
			return err
		}
	}
	return nil
}
