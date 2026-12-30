package approvals

import (
	"context"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/approvals"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/payload"
)

type deciding struct {
	_       payload.Strict
	Comment *string `json:"comment"`
	Final   bool    `json:"final,default"`
}

func locked(ctx context.Context, tx *database.Tx, id string) (*request, error) {
	known, err := lockRequest(ctx, tx, id)
	if err == nil && known == nil {
		err = missingRequest()
	}
	return known, err
}

func (d *deciding) on(written string, needed bool) (id string, comment *string, err error) {
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return "", nil, missingRequest()
	}
	var problems fault.Problems
	comment = commentOf(d.Comment, &problems)
	if needed && comment == nil {
		problems.Check("comment", "is required to reject a request")
	}
	return id, comment, problems.Failure(invalidRequest)
}

func reloaded(ctx context.Context, id string) (*shownRequest, error) {
	known, err := findRequest(ctx, id)
	if err != nil {
		return nil, err
	}
	if known == nil {
		return nil, missingRequest()
	}
	return showOne(ctx, known)
}

func decide(ctx context.Context, written string, chosen decision, sent *deciding) (*shownRequest, error) {
	id, comment, err := sent.on(written, chosen == rejected)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	refused := fault.New(fault.Forbidden, codeNotApprover, "you are not an approver of the current step of this request")
	user := actingUser(scope)
	if user == nil {
		return nil, refused
	}
	err = transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		known, err := locked(ctx, tx, id)
		if err != nil {
			return err
		}
		if known.Status != approvals.Pending {
			return notPending()
		}
		if !known.awaits(*user) {
			return refused
		}
		now := clock.Now()
		if err := known.recordDecision(ctx, tx, *user, chosen, comment, now); err != nil {
			return err
		}
		return known.settle(ctx, tx, &verdict{decision: chosen, user: *user, comment: comment, final: sent.Final, at: now})
	})
	if err != nil {
		return nil, err
	}
	return reloaded(ctx, id)
}

func notPending() error {
	return fault.New(fault.Conflict, codeNotPending, "the approval request is no longer pending")
}

type verdict struct {
	decision decision
	user     string
	comment  *string
	final    bool
	at       time.Time
}

func (r *request) resolve(status approvals.Status, by, comment *string, at time.Time) {
	r.Status, r.ResolvedAt, r.ResolvedBy, r.Resolution, r.UpdatedAt = status, &clock.Moment{Time: at}, by, comment, clock.Moment{Time: at}
}

func moved(from, to approvals.Status) change.Field {
	return change.Field{Field: "status", Old: from, New: to}
}

func (r *request) settle(ctx context.Context, tx *database.Tx, made *verdict) error {
	noted, step := change.Field{Field: "decision", New: made.decision}, r.Step
	if made.decision == rejected {
		r.resolve(approvals.Rejected, &made.user, made.comment, made.at)
		if err := requests.Update(ctx, tx, r); err != nil {
			return err
		}
		return r.publish(ctx, tx, approvals.EventRejected, happening{step: step, final: made.final, changes: []change.Field{moved(approvals.Pending, approvals.Rejected), noted}})
	}
	total, given := 0, 1
	for _, known := range r.Approvers {
		if known.Step == step {
			if total++; known.Decision != nil && *known.Decision == approved {
				given++
			}
		}
	}
	needed := anyone
	if step < len(r.Steps) {
		needed = r.Steps[step].Rule
	}
	switch {
	case !needed.satisfied(given, total):
		return r.publish(ctx, tx, eventDecided, happening{step: step, changes: []change.Field{noted}})
	case step+1 < len(r.Steps):
		return r.advance(ctx, tx, noted, made.at)
	}
	r.resolve(approvals.Approved, &made.user, made.comment, made.at)
	if err := requests.Update(ctx, tx, r); err != nil {
		return err
	}
	return r.publish(ctx, tx, approvals.EventApproved, happening{step: step, changes: []change.Field{moved(approvals.Pending, approvals.Approved), noted}})
}

func (r *request) advance(ctx context.Context, tx *database.Tx, noted change.Field, at time.Time) error {
	step := r.Step
	r.Step, r.UpdatedAt = step+1, clock.Moment{Time: at}
	if err := requests.Update(ctx, tx, r); err != nil {
		return err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	var owner *string
	if entity := registry.Find(r.RecordType); entity != nil {
		if owner, _, err = ownerOf(ctx, tx, entity, r.RecordID, nil); err != nil {
			return err
		}
	}
	chosen, err := r.approversOf(ctx, tx, r.Step, owner)
	if err != nil {
		return err
	}
	if len(chosen) == 0 {
		return r.withoutApprover(r.Step)
	}
	if err := r.await(ctx, tx, r.Step, chosen); err != nil {
		return err
	}
	return r.publish(ctx, tx, eventAdvanced, happening{step: r.Step, approvers: chosen, changes: []change.Field{noted, {Field: "current_step", Old: step, New: r.Step}}})
}

func cancelRequest(ctx context.Context, written string, sent *deciding) (*shownRequest, error) {
	id, comment, err := sent.on(written, false)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	err = transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		known, err := locked(ctx, tx, id)
		if err != nil {
			return err
		}
		if !known.requestedBy(scope.UserID) && !scope.Has(manage) {
			if known.decides(scope.UserID) {
				return scope.Require(manage)
			}
			return missingRequest()
		}
		if known.Status != approvals.Pending {
			return notPending()
		}
		return known.cancel(ctx, tx, comment)
	})
	if err != nil {
		return nil, err
	}
	return reloaded(ctx, id)
}

func revokeRequest(ctx context.Context, written string, sent *deciding) (*shownRequest, error) {
	if err := access.Require(ctx, manage); err != nil {
		return nil, err
	}
	id, comment, err := sent.on(written, false)
	if err != nil {
		return nil, err
	}
	err = transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		known, err := locked(ctx, tx, id)
		if err != nil {
			return err
		}
		if !known.unused() {
			return fault.New(fault.Conflict, codeNotRevocable, "only an approval that was not used yet can be revoked")
		}
		return known.cancel(ctx, tx, comment)
	})
	if err != nil {
		return nil, err
	}
	return reloaded(ctx, id)
}

type happening struct {
	step      int
	final     bool
	approvers []string
	changes   []change.Field
}

func (r *request) publish(ctx context.Context, tx *database.Tx, event string, what happening) error {
	content := map[string]any{
		"request_id": r.ID, "policy_id": r.PolicyID, "policy_key": r.PolicyKey, "policy_name": r.PolicyName, "moment": r.Moment, "target_id": r.TargetID,
		"record_type": r.RecordType, "record_id": r.RecordID, "requested_by": r.RequestedBy, "step": what.step, "comment": r.Comment, "resolution_comment": r.Resolution,
	}
	if what.final {
		content["final"] = true
	}
	if what.approvers != nil {
		content["approvers"] = what.approvers
	}
	subject := r.subject()
	return change.Record(ctx, tx, change.Mutation{Record: &subject, Type: event, Payload: content, Changes: append([]change.Field{{Field: "approval_request_id", New: r.ID}}, what.changes...)})
}

func (r *request) cancel(ctx context.Context, tx *database.Tx, reason *string) error {
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	before := r.Status
	r.resolve(approvals.Cancelled, actingUser(scope), reason, clock.Now())
	if err := requests.Update(ctx, tx, r); err != nil {
		return err
	}
	return r.publish(ctx, tx, approvals.EventCancelled, happening{step: r.Step, changes: []change.Field{moved(before, approvals.Cancelled)}})
}
