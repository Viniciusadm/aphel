package publication

import (
	"context"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/publication"
	"aphel/database"
	"aphel/fault"
	"aphel/jobs"
	"aphel/module"
	"aphel/query"
	"aphel/tenant"
)

const (
	activateJob    = "publication.activate"
	mostAttempts   = 10
	longestKey     = 80
	furthest       = 366 * 24 * time.Hour
	latestRequests = 5
	mostStatusIDs  = 100
)

func keyOf(written string) (string, error) {
	key := strings.TrimSpace(written)
	if key == "" || utf8.RuneCountInString(key) > longestKey {
		return "", invalid("idempotency_key", "must have between 1 and 80 characters")
	}
	return key, nil
}

func (r *request) notice() map[string]any {
	return map[string]any{"request_id": r.ID, "generation": r.Generation}
}

func (r *request) finish(status publication.RequestStatus, now time.Time) {
	at := clock.ExactAt(now)
	r.Status, r.CompletedAt = status, &at
}

func enqueue(ctx context.Context, tx *database.Tx, of *request, now time.Time) error {
	job := jobs.Job{
		Kind: activateJob, Payload: map[string]any{"request_id": of.ID}, MaxAttempts: mostAttempts,
		UniqueKey: "publication:" + of.ID + ":" + strconv.FormatInt(now.UnixMicro(), 10),
	}
	if of.RunAt != nil && of.RunAt.After(now) {
		job.RunAt = &of.RunAt.Time
	}
	_, err := jobs.Enqueue(ctx, tx, job)
	return err
}

func closeOpen(ctx context.Context, tx *database.Tx, of change.Ref, action publication.Action, now time.Time) error {
	open, err := openRequests(ctx, tx, of)
	if err != nil {
		return err
	}
	status, event := publication.Superseded, publication.EventSuperseded
	if action == publication.Withdraw {
		status, event = publication.Cancelled, publication.EventCancelled
	}
	for index := range open {
		closed := &open[index]
		closed.finish(status, now)
		if err := requests.Update(ctx, tx, closed); err != nil {
			return err
		}
		if err := change.Record(ctx, tx, change.Mutation{Record: &of, Type: event, Payload: closed.notice()}); err != nil {
			return err
		}
	}
	return nil
}

func open(ctx context.Context, tx *database.Tx, added *request) error {
	of, now := added.record(), clock.Now()
	known, err := lockSubject(ctx, tx, of)
	if err != nil {
		return err
	}
	if err := closeOpen(ctx, tx, of, added.Action, now); err != nil {
		return err
	}
	if err := advance(ctx, tx, of, known, now); err != nil {
		return err
	}
	added.ID, added.CreatedAt, added.Generation, added.ExpectedActive = clock.NewID(), clock.ExactAt(now), known.Generation, known.Active
	added.Status = publication.Ready
	if added.RunAt != nil {
		added.Status = publication.Scheduled
	}
	if err := requests.Insert(ctx, tx, added); err != nil {
		return err
	}
	return change.Record(ctx, tx, change.Mutation{Record: &of, Type: publication.EventRequested, Payload: map[string]any{
		"request_id": added.ID, "action": added.Action, "revision_id": added.RevisionID, "generation": added.Generation, "run_at": added.RunAt,
	}})
}

func submit(ctx context.Context, added *request) (*request, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	var repeated *request
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if repeated, err = requestByKey(ctx, tx, *added.RequestedBy, added.Key); err != nil {
			return err
		}
		if repeated != nil {
			if repeated.InputHash != added.InputHash {
				return fault.New(fault.Conflict, codeIdempotency, "the idempotency key was already used for a different command")
			}
			return nil
		}
		if err := open(ctx, tx, added); err != nil {
			return err
		}
		return enqueue(ctx, tx, added, added.CreatedAt.Time)
	})
	if err != nil || repeated != nil {
		return repeated, err
	}
	return processNow(ctx, added)
}

func processNow(ctx context.Context, known *request) (*request, error) {
	if known.Status == publication.Ready {
		if err := process(ctx, known.ID, true); err != nil {
			slog.WarnContext(ctx, "publication will be retried by the worker", "request", known.ID, "error", err)
		}
	}
	found, err := requestByID(ctx, known.ID)
	if err == nil && found == nil {
		err = requestNotFound()
	}
	return found, err
}

func requestPublication(ctx context.Context, input publication.RequestInput) (*request, error) {
	user, err := person(ctx)
	if err != nil {
		return nil, err
	}
	key, err := keyOf(input.Key)
	if err != nil {
		return nil, err
	}
	found, of, err := revisionTarget(ctx, input.RevisionID)
	if err != nil {
		return nil, err
	}
	if err := of.mayPublish(ctx); err != nil {
		return nil, err
	}
	now := clock.Now()
	at := input.At
	if at != nil && !at.After(now) {
		at = nil
	}
	if at != nil && at.After(now.Add(furthest)) {
		return nil, invalid("at", "must be within one year")
	}
	runAt := clock.OptionalExact(at)
	hash, _, err := digest(map[string]any{"action": publication.Activate, "revision_id": found.ID, "at": runAt})
	if err != nil {
		return nil, err
	}
	return submit(ctx, &request{
		RecordType: of.record.Type, RecordID: of.record.ID, Action: publication.Activate, RevisionID: &found.ID, RunAt: runAt,
		RequestedBy: &user, Key: key, InputHash: hash,
	})
}

func withdraw(ctx context.Context, input publication.WithdrawInput) (*request, error) {
	user, err := person(ctx)
	if err != nil {
		return nil, err
	}
	key, err := keyOf(input.Key)
	if err != nil {
		return nil, err
	}
	of, err := writtenTarget(ctx, input.RecordType, input.RecordID)
	if err != nil {
		return nil, err
	}
	if err := of.mayPublish(ctx); err != nil {
		return nil, err
	}
	hash, _, err := digest(map[string]any{"action": publication.Withdraw, "record_type": of.record.Type, "record_id": of.record.ID})
	if err != nil {
		return nil, err
	}
	return submit(ctx, &request{
		RecordType: of.record.Type, RecordID: of.record.ID, Action: publication.Withdraw, RequestedBy: &user, Key: key, InputHash: hash,
	})
}

func revise(ctx context.Context, written string, work func(tx *database.Tx, locked *request) error) (*request, error) {
	if _, err := person(ctx); err != nil {
		return nil, err
	}
	id, ok := clock.ParseID(written)
	if !ok {
		return nil, requestNotFound()
	}
	known, err := requestByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if known == nil {
		return nil, requestNotFound()
	}
	of, err := visibleTarget(ctx, known.RecordType, known.RecordID)
	if err != nil {
		if transient(err) {
			return nil, err
		}
		return nil, requestNotFound()
	}
	if err := of.mayPublish(ctx); err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	var locked *request
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if locked, err = lockRequest(ctx, tx, id); err != nil {
			return err
		}
		if locked == nil {
			return requestNotFound()
		}
		return work(tx, locked)
	})
	return locked, err
}

func cancel(ctx context.Context, id string) (*request, error) {
	return revise(ctx, id, func(tx *database.Tx, locked *request) error {
		if !locked.Status.Open() {
			return fault.New(fault.Conflict, codeRequestNotOpen, "the publication request is no longer open")
		}
		locked.finish(publication.Cancelled, clock.Now())
		if err := requests.Update(ctx, tx, locked); err != nil {
			return err
		}
		of := locked.record()
		return change.Record(ctx, tx, change.Mutation{Record: &of, Type: publication.EventCancelled, Payload: locked.notice()})
	})
}

func retry(ctx context.Context, id string) (*request, error) {
	again, err := revise(ctx, id, func(tx *database.Tx, locked *request) error {
		if locked.Status != publication.Failed {
			return fault.New(fault.Conflict, codeRequestNotFailed, "only a failed publication request can be retried")
		}
		locked.Status, locked.Attempts, locked.Reason, locked.CompletedAt, locked.RunAt = publication.Ready, 0, nil, nil, nil
		if err := requests.Update(ctx, tx, locked); err != nil {
			return err
		}
		return enqueue(ctx, tx, locked, clock.Now())
	})
	if err != nil {
		return nil, err
	}
	return processNow(ctx, again)
}

func requestedIDs(written string) ([]string, error) {
	var ids []string
	for text := range strings.SplitSeq(written, ",") {
		if strings.TrimSpace(text) == "" {
			continue
		}
		id, ok := clock.ParseID(text)
		if !ok {
			return nil, invalid("record_ids", "must be record ids separated by commas")
		}
		ids = append(ids, id)
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if len(ids) > mostStatusIDs {
		return nil, invalid("record_ids", "can list at most 100 records")
	}
	return ids, nil
}

type recordStatus struct {
	RecordID  string               `json:"record_id"`
	Published bool                 `json:"published"`
	Open      *publication.Request `json:"open_request"`
}

func statuses(ctx context.Context, kind, written string) ([]recordStatus, error) {
	kind = strings.TrimSpace(kind)
	if _, err := definitionOf(ctx, kind); err != nil {
		return nil, err
	}
	ids, err := requestedIDs(written)
	if err != nil || len(ids) == 0 {
		return []recordStatus{}, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	visible, err := query.Among(ctx, db, registry.Find(kind), ids)
	if err != nil || len(visible) == 0 {
		return []recordStatus{}, err
	}
	published, err := publishedAmong(ctx, kind, visible)
	if err != nil {
		return nil, err
	}
	waiting, err := openAmong(ctx, kind, visible)
	found := make([]recordStatus, len(visible))
	for index, id := range visible {
		found[index] = recordStatus{RecordID: id, Published: slices.Contains(published, id), Open: waiting[id].shown()}
	}
	return found, err
}
