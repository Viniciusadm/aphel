package publication

import (
	"context"
	"errors"
	"maps"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/approvals"
	"aphel/contracts/publication"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/record"
	"aphel/records"
	"aphel/tenant"
)

const (
	approvalsModule  = "approvals"
	activateTrigger  = "publication.activate"
	longestReason    = 64
	timestampOfField = "2006-01-02T15:04:05.000000Z"
)

func moduleContext(ctx context.Context) context.Context {
	return access.With(ctx, access.System().ActingAs(change.ModuleExecutor, publication.Key))
}

func emit(ctx context.Context, tx *database.Tx, of *request, event string, extra map[string]any) error {
	record := of.record()
	content := map[string]any{
		"request_id": of.ID, "action": of.Action, "revision_id": of.RevisionID, "generation": of.Generation, "requested_by": of.RequestedBy,
	}
	maps.Copy(content, extra)
	return change.Record(ctx, tx, change.Mutation{Record: &record, Type: event, Payload: content})
}

func shortened(reason string) *string {
	if letters := []rune(reason); len(letters) > longestReason {
		reason = string(letters[:longestReason])
	}
	return &reason
}

func settle(ctx context.Context, id string, status publication.RequestStatus, reason string) error {
	ctx = moduleContext(ctx)
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		found, err := lockRequest(ctx, tx, id)
		if err != nil || found == nil || !found.Status.Open() {
			return err
		}
		found.Reason = shortened(reason)
		found.finish(status, clock.Now())
		if err := requests.Update(ctx, tx, found); err != nil {
			return err
		}
		event := publication.EventBlocked
		if status == publication.Failed {
			event = publication.EventFailed
		}
		return emit(ctx, tx, found, event, map[string]any{"reason": found.Reason})
	})
}

func process(ctx context.Context, id string, asCaller bool) error {
	var requester *access.Scope
	if asCaller {
		scope, err := access.From(ctx)
		if err != nil {
			return err
		}
		requester = scope
	}
	ctx = moduleContext(ctx)
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error { return attempt(ctx, tx, id, requester) })
	if err == nil || transient(err) {
		return err
	}
	return settle(ctx, id, publication.Blocked, reasonOf(err))
}

func attempt(ctx context.Context, tx *database.Tx, id string, requester *access.Scope) error {
	found, err := lockRequest(ctx, tx, id)
	if err != nil || found == nil {
		return err
	}
	now := clock.Now()
	due := found.Status == publication.Scheduled && (found.RunAt == nil || !found.RunAt.After(now))
	if found.Status != publication.Ready && !due {
		return nil
	}
	known, err := lockSubject(ctx, tx, found.record())
	if err != nil {
		return err
	}
	if known.Generation != found.Generation || !same(known.Active, found.ExpectedActive) {
		found.finish(publication.Superseded, now)
		if err := requests.Update(ctx, tx, found); err != nil {
			return err
		}
		return emit(ctx, tx, found, publication.EventSuperseded, nil)
	}
	of, scope, err := authorized(ctx, found, requester)
	if err != nil {
		return err
	}
	run := &projection{request: found, subject: known, definition: of, starter: change.ActorOf(scope), now: now}
	ctx = access.With(ctx, scope.ActingAs(change.ModuleExecutor, publication.Key))
	if found.Action == publication.Withdraw {
		return run.withdraw(ctx, tx)
	}
	return run.activate(ctx, tx)
}

func same(left, right *string) bool {
	return left == right || left != nil && right != nil && *left == *right
}

func authorized(ctx context.Context, of *request, requester *access.Scope) (*definition, *access.Scope, error) {
	unauthorized := fault.New(fault.Forbidden, codeUnauthorized, "the requester can no longer publish")
	if requester == nil && of.RequestedBy != nil {
		app, err := module.From(ctx)
		if err != nil {
			return nil, nil, err
		}
		if requester, err = app.LoadScope(ctx, *of.RequestedBy); err != nil {
			return nil, nil, err
		}
	}
	if requester == nil {
		return nil, nil, unauthorized
	}
	found, err := definitionOf(ctx, of.RecordType)
	if err != nil {
		return nil, nil, err
	}
	if !requester.Has(found.permission) {
		return nil, nil, unauthorized
	}
	return found, requester, nil
}

type projection struct {
	request    *request
	subject    *subject
	definition *definition
	revision   *revision
	starter    change.Actor
	now        time.Time
}

func (p *projection) activate(ctx context.Context, tx *database.Tx) error {
	if p.request.RevisionID == nil {
		return revisionNotFound()
	}
	found, err := revisions.Find(ctx, tx, *p.request.RevisionID)
	if err != nil {
		return err
	}
	if found == nil || found.record() != p.request.record() {
		return revisionNotFound()
	}
	waits, err := awaitsApproval(ctx, tx, found)
	if err != nil {
		return err
	}
	if waits {
		p.request.Status = publication.AwaitingApproval
		return requests.Update(ctx, tx, p.request)
	}
	p.revision = found
	return p.complete(ctx, tx, p.activated(), nil)
}

func (p *projection) withdraw(ctx context.Context, tx *database.Tx) error {
	if p.subject.Active == nil {
		p.request.Reason = shortened(codeNothingPublished)
		p.request.finish(publication.Completed, p.now)
		return requests.Update(ctx, tx, p.request)
	}
	return p.complete(ctx, tx, record.Values{stateField: publication.Withdrawn}, nil)
}

func (p *projection) activated() record.Values {
	at := p.now.Format(timestampOfField)
	values := record.Values{stateField: publication.Published, revisedAtField: at}
	for _, mapped := range p.definition.fields {
		values[mapped.published] = p.revision.Payload.Fields[mapped.draft]
	}
	if p.subject.FirstPublished == nil {
		values[publishedAtField] = at
	}
	return values
}

func (p *projection) complete(ctx context.Context, tx *database.Tx, values record.Values, extra map[string]any) error {
	execution, err := change.ModuleExecution(ctx, publication.Key, activateTrigger, &p.starter)
	if err != nil {
		return err
	}
	ctx = execution.Within(ctx)
	of := p.request.record()
	if err := records.UpdateIn(ctx, tx, p.definition.entity, of.ID, values); err != nil {
		if records.IsMissing(p.definition.entity, err) {
			return recordNotFound()
		}
		return err
	}
	event, content := publication.EventWithdrawn, map[string]any{"payload_hash": nil}
	var active *string
	if p.revision != nil {
		event, active, content["payload_hash"] = publication.EventActivated, &p.revision.ID, p.revision.PayloadHash
	}
	if err := setActive(ctx, tx, of, active, p.now); err != nil {
		return err
	}
	p.request.Attempts++
	p.request.finish(publication.Completed, p.now)
	if err := requests.Update(ctx, tx, p.request); err != nil {
		return err
	}
	maps.Copy(content, extra)
	return emit(ctx, tx, p.request, event, content)
}

func awaitsApproval(ctx context.Context, tx *database.Tx, found *revision) (bool, error) {
	app, err := module.From(ctx)
	if err != nil {
		return false, err
	}
	state, err := app.State(ctx)
	if err != nil {
		return false, err
	}
	if !state.Enabled(approvalsModule) {
		required, err := approvals.ProviderRequired(ctx, found.RecordType, publication.ActivateMoment)
		if err == nil && required {
			err = fault.New(fault.Conflict, codeApprovalUnavailable, "the record has an active approval policy; enable its approval provider before publishing")
		}
		return false, err
	}
	gate, err := module.Require[approvals.Gate](ctx, codeApprovalUnavailable, "approvals are enabled but cannot be evaluated")
	if err != nil {
		return false, err
	}
	checkpoint := approvals.Checkpoint{Record: found.record(), Moment: publication.ActivateMoment, TargetID: &found.ID}
	switch err := gate.Check(ctx, tx, checkpoint); {
	case fault.Is(err, approvals.CodePending):
		return true, nil
	case !fault.Is(err, approvals.CodeRequired):
		return false, err
	}
	outcome, err := gate.Submit(ctx, tx, approvals.Submission{Checkpoint: checkpoint})
	if err != nil {
		return false, err
	}
	if outcome.Required && !outcome.Approved {
		return true, nil
	}
	return false, gate.Check(ctx, tx, checkpoint)
}

type publisher struct{}

var _ publication.Publisher = publisher{}

func (publisher) Publish(ctx context.Context, tx *database.Tx, of change.Ref, reason string) error {
	found, err := definitionOf(ctx, of.Type)
	if err != nil {
		return err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	if err := scope.Require(found.permission); err != nil {
		return err
	}
	user := records.Creator(ctx)
	captured, err := captureIn(ctx, tx, &target{found, of}, nil, &reason, user)
	if err != nil {
		return err
	}
	hash, _, err := digest(map[string]any{"action": publication.Activate, "revision_id": captured.ID, "reason": reason})
	if err != nil {
		return err
	}
	added := &request{
		RecordType: of.Type, RecordID: of.ID, Action: publication.Activate, RevisionID: &captured.ID, RequestedBy: user,
		Key: reason + ":" + clock.NewID(), InputHash: hash,
	}
	if err := open(ctx, tx, added); err != nil {
		return err
	}
	known, err := lockSubject(ctx, tx, of)
	if err != nil {
		return err
	}
	if known == nil {
		return errors.New("the publication subject is missing")
	}
	added.Reason = shortened(reason)
	run := &projection{request: added, subject: known, definition: found, revision: captured, starter: change.ActorOf(scope), now: clock.Now()}
	return run.complete(access.With(ctx, scope.ActingAs(change.ModuleExecutor, publication.Key)), tx, run.activated(), map[string]any{"reason": reason})
}
