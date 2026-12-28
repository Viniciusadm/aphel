package imports

import (
	"context"
	"fmt"
	"sync"

	"aphel/change"
	"aphel/contracts/assignment"
	"aphel/contracts/imports"
	"aphel/database"
	"aphel/fault"
	"aphel/payload"
	"aphel/record"
	"aphel/records"
)

type ready struct {
	index     int
	plan      *planned
	duplicate string
	failed    []rowError
}

func (e *evaluator) prepare(ctx context.Context, one *row, known *memory) (*ready, error) {
	plan := e.plan(one.Cells)
	if !e.job.updates() {
		plan.errors, plan.missing = append(plan.errors, plan.missing...), nil
	}
	if len(plan.errors) == 0 {
		if err := e.resolve(ctx, plan, known, true); err != nil {
			return nil, err
		}
	}
	prepared := &ready{index: one.Index, plan: plan, failed: plan.errors}
	if len(plan.errors) > 0 {
		return prepared, nil
	}
	if e.job.checksDuplicates() {
		prepared.duplicate = e.duplicate(plan)
	}
	if prepared.duplicate == "" && len(plan.missing) > 0 {
		prepared.failed = plan.missing
	}
	return prepared, nil
}

func (e *evaluator) batch(ctx context.Context, rows []row, known *memory) error {
	circumstances := change.From(ctx)
	circumstances.Origin = &change.Origin{Kind: origin, ID: &e.job.ID}
	ctx = change.With(ctx, circumstances)
	var groups [][]*ready
	places := map[string]int{}
	for index := range rows {
		prepared, err := e.prepare(ctx, &rows[index], known)
		if err != nil {
			return err
		}
		if place, seen := places[prepared.duplicate]; seen && prepared.duplicate != "" {
			groups[place] = append(groups[place], prepared)
			continue
		}
		places[prepared.duplicate] = len(groups)
		groups = append(groups, []*ready{prepared})
	}
	waiting, failures := make(chan []*ready), make(chan error, writersAtOnce)
	var writers sync.WaitGroup
	for range min(writersAtOnce, len(groups)) {
		writers.Go(func() {
			var failure error
			for group := range waiting {
				if failure == nil {
					failure = e.writeGroup(ctx, group)
				}
			}
			failures <- failure
		})
	}
	for _, group := range groups {
		waiting <- group
	}
	close(waiting)
	writers.Wait()
	close(failures)
	for failure := range failures {
		if failure != nil {
			return failure
		}
	}
	return nil
}

func (e *evaluator) writeGroup(ctx context.Context, group []*ready) error {
	for _, prepared := range group {
		done := outcome{index: prepared.index, status: rowFailed, errors: prepared.failed}
		if len(prepared.failed) == 0 {
			var err error
			if done, err = e.write(ctx, prepared); err != nil {
				return err
			}
		}
		if done.action == created {
			continue
		}
		if err := done.store(ctx, e.job.ID); err != nil {
			return err
		}
	}
	return nil
}

func (e *evaluator) existing(ctx context.Context, duplicate string) (string, error) {
	if duplicate == "" {
		return "", nil
	}
	return duplicateOf(ctx, e.set.Entity, columnsOf(e.job.Options.DuplicateKey, e.set.Entity), duplicate)
}

func (e *evaluator) write(ctx context.Context, prepared *ready) (outcome, error) {
	existing, err := e.existing(ctx, prepared.duplicate)
	if err != nil {
		return outcome{}, err
	}
	if existing == "" && len(prepared.plan.missing) > 0 {
		return outcome{index: prepared.index, status: rowFailed, errors: prepared.plan.missing}, nil
	}
	if existing != "" && e.job.Options.DuplicateStrategy == imports.Skip {
		return outcome{index: prepared.index, status: rowSkipped, action: "skipped", record: existing}, nil
	}
	done := outcome{index: prepared.index, status: rowImported, action: updated, record: existing}
	body := prepared.plan.body()
	if existing != "" {
		var input *records.Input
		if input, err = inputOf(e.set.Entity, body); err == nil {
			err = records.Update(marking(ctx, e.job, prepared.index, updated), e.set.Entity, existing, input)
		}
	} else {
		done.action = created
		if err = e.distribute(ctx, prepared, body); err == nil {
			done.record, err = createRecord(marking(ctx, e.job, prepared.index, created), e.job.RecordType, body)
		}
	}
	if err != nil && isRowError(err) {
		return outcome{index: prepared.index, status: rowFailed, errors: e.errorsFrom(err)}, nil
	}
	return done, err
}

func inputOf(entity *record.Entity, body record.Values) (*records.Input, error) {
	content, err := payload.Encode(body)
	if err != nil {
		return nil, err
	}
	return records.ReadBody(entity, content)
}

func createRecord(ctx context.Context, kind string, body record.Values) (string, error) {
	entity, err := importable(ctx, kind)
	if err != nil {
		return "", err
	}
	if entity == nil {
		return "", fault.New(fault.Validation, "", kind+" records cannot be imported")
	}
	input, err := inputOf(entity, body)
	if err != nil {
		return "", err
	}
	return records.Create(ctx, entity, input)
}

func ruleUsable(ctx context.Context, rule, kind string) (bool, error) {
	selector, err := assignment.SelectorOf(ctx)
	if err != nil || selector == nil {
		return false, err
	}
	return selector.Usable(ctx, rule, kind)
}

func (e *evaluator) distribute(ctx context.Context, prepared *ready, body record.Values) error {
	rule := e.job.Options.DistributionRuleID
	if rule == nil || prepared.plan.text(ownerField) != "" {
		return nil
	}
	selector, err := assignment.SelectorOf(ctx)
	if err != nil || selector == nil {
		return err
	}
	values := record.Values{}
	for _, source := range []record.Values{prepared.plan.custom, prepared.plan.native} {
		for key, value := range source {
			values[key] = value
		}
	}
	owner, err := selector.Select(ctx, *rule, e.job.RecordType, values, origin, fmt.Sprintf("import:%s:%d", e.job.ID, prepared.index))
	if err == nil && owner != nil {
		body[ownerField] = *owner
	}
	return err
}

type markKey struct{}

type mark struct {
	job, kind, action string
	index             int
}

func marking(ctx context.Context, known *job, index int, action string) context.Context {
	return context.WithValue(ctx, markKey{}, mark{known.ID, known.RecordType, action, index})
}

var marked = &record.Hooks{Saved: func(ctx context.Context, tx *database.Tx, write *record.Write) error {
	known, writing := ctx.Value(markKey{}).(mark)
	if !writing || write.Record.Type != known.kind {
		return nil
	}
	return known.store(ctx, tx, write.Record.ID)
}}
