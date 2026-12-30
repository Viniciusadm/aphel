package approvals

import (
	"context"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/approvals"
	"aphel/contracts/crm"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/record"
)

const (
	eventRequested = "approval.requested"
	eventAdvanced  = "approval.step_advanced"
	eventDecided   = "approval.decision_recorded"
	eventOverdue   = "approval.overdue"

	codeNoApprover    = "approval_no_approver"
	codeUnknownMoment = "approval_moment_unknown"
)

type gate struct{}

func moments(ctx context.Context) ([]approvals.MomentDefinition, error) {
	known := []approvals.MomentDefinition{
		{Moment: approvals.StageChange, Label: "Stage change", Target: approvals.PolicyTarget},
		{Moment: approvals.QuoteSend, Label: "Quote send", Target: approvals.NoTarget, RecordTypes: []string{crm.Quote}},
		{Moment: approvals.OnDemand, Label: "On demand", Target: approvals.NoTarget},
	}
	sources, err := module.AllExtensions[approvals.MomentSource](ctx)
	if err != nil {
		return nil, err
	}
	for _, source := range sources {
		more, err := source(ctx)
		if err != nil {
			return nil, err
		}
		for _, one := range more {
			if !slices.ContainsFunc(known, func(earlier approvals.MomentDefinition) bool { return earlier.Moment == one.Moment }) {
				known = append(known, one)
			}
		}
	}
	return known, nil
}

func momentOf(ctx context.Context, written string) (*approvals.MomentDefinition, error) {
	wanted, valid := approvals.ParseMoment(written)
	if !valid {
		return nil, nil
	}
	known, err := moments(ctx)
	if err != nil {
		return nil, err
	}
	if position := slices.IndexFunc(known, func(one approvals.MomentDefinition) bool { return one.Moment == wanted }); position >= 0 {
		return &known[position], nil
	}
	return nil, nil
}

func about(checkpoint *approvals.Checkpoint) map[string]any {
	return map[string]any{"record_type": checkpoint.Record.Type, "record_id": checkpoint.Record.ID, "moment": checkpoint.Moment, "target_id": checkpoint.TargetID}
}

func pendingError(of *request, fields []string) error {
	details := about(&approvals.Checkpoint{Record: of.subject(), Moment: of.Moment, TargetID: of.TargetID})
	details["request_id"] = of.ID
	if fields != nil {
		details["fields"] = fields
	}
	return fault.New(fault.Conflict, approvals.CodePending, "an approval request is pending for this record").WithDetails(details)
}

func requiredError(checkpoint *approvals.Checkpoint, missing []policy) error {
	details, named := about(checkpoint), make([]any, len(missing))
	for index, known := range missing {
		named[index] = map[string]any{"id": known.ID, "key": known.Key, "name": known.Name}
	}
	details["policies"] = named
	return fault.New(fault.Conflict, approvals.CodeRequired, "this change requires an approval").WithDetails(details)
}

func applicable(ctx context.Context, tx *database.Tx, checkpoint *approvals.Checkpoint) ([]policy, error) {
	known, err := momentOf(ctx, string(checkpoint.Moment))
	if err != nil {
		return nil, err
	}
	target := checkpoint.TargetID
	if known != nil && known.Target == approvals.SubjectTarget {
		target = nil
	}
	active, err := activePolicies(ctx, tx, checkpoint.Record.Type, checkpoint.Moment, target)
	if err != nil || len(active) == 0 {
		return nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	entity, err := registry.Require(checkpoint.Record.Type)
	if err != nil {
		return nil, err
	}
	var matched []policy
	for _, one := range active {
		applies, err := one.matches(ctx, tx, entity, checkpoint.Record.ID)
		if err != nil {
			return nil, err
		}
		if applies {
			matched = append(matched, one)
		}
	}
	return matched, nil
}

func (gate) Check(ctx context.Context, tx *database.Tx, checkpoint approvals.Checkpoint) error {
	needed, err := applicable(ctx, tx, &checkpoint)
	if err != nil || len(needed) == 0 {
		return err
	}
	open, err := openRequests(ctx, tx, &checkpoint)
	if err != nil {
		return err
	}
	for _, one := range needed {
		for index := range open {
			if open[index].of(&one) && open[index].Status == approvals.Pending {
				return pendingError(&open[index], nil)
			}
		}
	}
	var consumed []string
	var missing []policy
	for _, one := range needed {
		position := slices.IndexFunc(open, func(known request) bool { return known.of(&one) && known.allows(&one) })
		if position < 0 {
			missing = append(missing, one)
		} else {
			consumed = append(consumed, open[position].ID)
		}
	}
	if len(missing) > 0 {
		return requiredError(&checkpoint, missing)
	}
	return consume(ctx, tx, consumed, clock.Now())
}

func checkTarget(ctx context.Context, checkpoint *approvals.Checkpoint) error {
	known, err := momentOf(ctx, string(checkpoint.Moment))
	if err != nil {
		return err
	}
	if known == nil {
		refused := fault.Field(invalidRequest, "moment", "is not a known approval moment")
		refused.Code = codeUnknownMoment
		return refused
	}
	switch {
	case known.Target != approvals.NoTarget && checkpoint.TargetID == nil:
		return fault.Field(invalidRequest, "target_id", "is required for this moment")
	case known.Target == approvals.NoTarget && checkpoint.TargetID != nil:
		return fault.Field(invalidRequest, "target_id", "must be empty for this moment")
	}
	return nil
}

func (gate) Submit(ctx context.Context, tx *database.Tx, wanted approvals.Submission) (*approvals.Outcome, error) {
	return submit(ctx, tx, wanted, "")
}

func editable(ctx context.Context, tx *database.Tx, subject change.Ref) (*string, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	entity, err := registry.Require(subject.Type)
	if err != nil {
		return nil, err
	}
	if entity.Update == "" {
		return nil, fault.Newf(fault.Validation, codeRecordMissing, "records of type %s cannot be edited", entity.Type)
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	visible, err := scope.Visible(entity.Update)
	if err != nil {
		return nil, err
	}
	owner, exists, err := ownerOf(ctx, tx, entity, subject.ID, &visible)
	if err == nil && !exists {
		err = missingRecord()
	}
	return owner, err
}

func submit(ctx context.Context, tx *database.Tx, wanted approvals.Submission, only string) (*approvals.Outcome, error) {
	if err := checkTarget(ctx, &wanted.Checkpoint); err != nil {
		return nil, err
	}
	var problems fault.Problems
	comment := commentOf(wanted.Comment, &problems)
	if err := problems.Failure(invalidRequest); err != nil {
		return nil, err
	}
	owner, err := editable(ctx, tx, wanted.Record)
	if err != nil {
		return nil, err
	}
	needed, err := applicable(ctx, tx, &wanted.Checkpoint)
	if err != nil {
		return nil, err
	}
	if only != "" {
		needed = slices.DeleteFunc(needed, func(known policy) bool { return known.Key != only })
	}
	outcome := &approvals.Outcome{}
	if len(needed) == 0 {
		return outcome, nil
	}
	open, err := openRequests(ctx, tx, &wanted.Checkpoint)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	var pending, allowed []approvals.Request
	for index := range needed {
		one := &needed[index]
		mine := slices.DeleteFunc(slices.Clone(open), func(known request) bool { return !known.of(one) })
		if position := slices.IndexFunc(mine, func(known request) bool { return known.Status == approvals.Pending }); position >= 0 {
			pending = append(pending, mine[position].contract())
			continue
		}
		if position := slices.IndexFunc(mine, func(known request) bool { return known.allows(one) }); position >= 0 {
			allowed = append(allowed, mine[position].contract())
			continue
		}
		added := one.request(&wanted.Checkpoint, comment, actingUser(scope), clock.Now())
		if err := added.start(ctx, tx, owner); err != nil {
			return nil, err
		}
		pending = append(pending, added.contract())
	}
	if outcome.Required = true; len(pending) == 0 {
		outcome.Approved, outcome.Requests = true, allowed
		return outcome, nil
	}
	outcome.Requests = pending
	return outcome, nil
}

func (p *policy) request(checkpoint *approvals.Checkpoint, comment, requester *string, now time.Time) *request {
	at := clock.Moment{Time: now}
	added := &request{
		ID: clock.NewID(), PolicyID: &p.ID, PolicyKey: &p.Key, PolicyName: p.Name, RecordType: checkpoint.Record.Type, RecordID: checkpoint.Record.ID,
		Moment: checkpoint.Moment, TargetID: checkpoint.TargetID, PolicyVersion: &p.Version, Status: approvals.Pending, Steps: p.taken(), Locked: p.Locked,
		Comment: comment, RequestedBy: requester, RequestedAt: at, UpdatedAt: at,
	}
	if p.DueHours != nil && *p.DueHours >= 1 && *p.DueHours <= mostHours {
		added.DueAt = &clock.Moment{Time: now.Add(time.Duration(*p.DueHours) * time.Hour)}
	}
	return added
}

func (r *request) start(ctx context.Context, tx *database.Tx, owner *string) error {
	var first []string
	for index := range r.Steps {
		chosen, err := r.approversOf(ctx, tx, index, owner)
		if err != nil {
			return err
		}
		if len(chosen) == 0 {
			return r.withoutApprover(index)
		}
		if index == 0 {
			first = chosen
		}
	}
	if err := requests.Insert(ctx, tx, r); err != nil {
		return err
	}
	if len(first) > 0 {
		if err := r.await(ctx, tx, 0, first); err != nil {
			return err
		}
	}
	return r.publish(ctx, tx, eventRequested, happening{approvers: append([]string{}, first...), changes: []change.Field{{Field: "status", New: approvals.Pending}}})
}

func (r *request) withoutApprover(index int) error {
	var name *string
	if index < len(r.Steps) {
		name = r.Steps[index].Name
	}
	return fault.New(fault.Conflict, codeNoApprover, "no eligible approver for this approval step").WithDetails(map[string]any{
		"policy_id": r.PolicyID, "policy_key": r.PolicyKey, "policy_name": r.PolicyName, "record_type": r.RecordType, "record_id": r.RecordID, "step": index, "step_name": name,
	})
}

func (r *request) approversOf(ctx context.Context, tx *database.Tx, index int, owner *string) ([]string, error) {
	if index >= len(r.Steps) {
		return nil, nil
	}
	others := func(users []string, err error) ([]string, error) {
		return slices.DeleteFunc(users, r.requestedBy), err
	}
	chosen, err := others(r.Steps[index].approvers(ctx, tx, owner))
	if err != nil || len(chosen) > 0 {
		return chosen, err
	}
	return others(managers(ctx, tx))
}

func cancelOf(ctx context.Context, tx *database.Tx, policyID, reason string) error {
	pending, err := pendingOf(ctx, tx, policyID)
	if err != nil {
		return err
	}
	return cancelAll(ctx, tx, pending, reason)
}

func cancelAll(ctx context.Context, tx *database.Tx, pending []request, reason string) error {
	for index := range pending {
		if err := pending[index].cancel(ctx, tx, &reason); err != nil {
			return err
		}
	}
	return nil
}

func (gate) CancelOpen(ctx context.Context, tx *database.Tx, subject change.Ref, reason string) (int, error) {
	pending, err := pendingFor(ctx, tx, subject)
	if err != nil {
		return 0, err
	}
	if err := cancelAll(ctx, tx, pending, reason); err != nil {
		return 0, err
	}
	return len(pending), consumeAll(ctx, tx, subject, clock.Now())
}

func (gate) RequestsFor(ctx context.Context, subject change.Ref) ([]approvals.Request, error) {
	if err := ensureReadable(ctx, subject); err != nil {
		return nil, err
	}
	known, err := requestsFor(ctx, subject)
	shown := make([]approvals.Request, len(known))
	for index := range known {
		shown[index] = known[index].contract()
	}
	return shown, err
}

func (gate) RetainedTargets(ctx context.Context, subject change.Ref, moment approvals.Moment) ([]string, error) {
	known, err := requestsFor(ctx, subject)
	var targets []string
	for index := range known {
		one := &known[index]
		if one.Moment == moment && one.TargetID != nil && (one.Status == approvals.Pending || one.unused()) {
			targets = append(targets, *one.TargetID)
		}
	}
	return targets, err
}

func locks(fields []string, field string) bool {
	return len(fields) == 0 || slices.ContainsFunc(fields, func(locked string) bool { return locked == field || strings.HasPrefix(field, locked+".") })
}

func guard(ctx context.Context, tx *database.Tx, write *record.Write) error {
	if write.Mode != record.Updating || len(write.Changes) == 0 {
		return nil
	}
	pending, err := pendingFor(ctx, tx, write.Record)
	if err != nil {
		return err
	}
	for index := range pending {
		var fields []string
		for _, changed := range write.Changes {
			if locks(pending[index].Locked, changed.Field) {
				fields = append(fields, changed.Field)
			}
		}
		if len(fields) > 0 {
			return pendingError(&pending[index], fields)
		}
	}
	moved := write.Changed(stageField)
	if moved == nil {
		return nil
	}
	stage, valid := clock.ParseID(textOf(moved.New))
	if !valid {
		return nil
	}
	return gate{}.Check(ctx, tx, approvals.Checkpoint{Record: write.Record, Moment: approvals.StageChange, TargetID: &stage})
}

func textOf(value any) string {
	switch value := value.(type) {
	case string:
		return value
	case *string:
		if value != nil {
			return *value
		}
	}
	return ""
}
