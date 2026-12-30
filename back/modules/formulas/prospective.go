package formulas

import (
	"context"
	"maps"
	"unicode/utf8"

	"aphel/access"
	"aphel/clock"
	contract "aphel/contracts/formulas"
	"aphel/database"
	"aphel/field"
	"aphel/fields"
	"aphel/formula"
	"aphel/period"
	"aphel/query"
	"aphel/record"
)

const recordPath = "record"

func notBoolean(expression string, kind formula.Kind) *formula.Error {
	return &formula.Error{
		Code: formula.CodeIncompatible, Message: "the condition results in " + kind.String() + " and must result in a boolean",
		End: utf8.RuneCountInString(expression),
	}
}

func condition(expression string, names formula.Names) (*formula.Compiled, []*formula.Error) {
	compiled, errors := formula.Compile(expression, names)
	if errors == nil && compiled.Kind != formula.Boolean {
		return nil, []*formula.Error{notBoolean(expression, compiled.Kind)}
	}
	return compiled, errors
}

func subjectOf(ctx context.Context, recordType string) (*subject, error) {
	workspace, err := newWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	entity, err := workspace.registry.Require(recordType)
	if err != nil {
		return nil, err
	}
	return workspace.subject(ctx, entity)
}

func (service) Check(ctx context.Context, recordType, expression string, key *string) (*contract.Check, error) {
	subject, err := subjectOf(ctx, recordType)
	if err != nil {
		return nil, err
	}
	found := &contract.Check{FieldExists: key == nil || subject.find(*key) != nil}
	if utf8.RuneCountInString(expression) <= field.LongestFormula {
		_, errors := condition(expression, subject)
		found.Errors = described(errors)
	}
	return found, nil
}

func (service) Preview(ctx context.Context, request contract.PreviewRequest) (*contract.Preview, *bool, error) {
	request.ResultType = string(formula.Boolean)
	answer, err := previewed(ctx, &request)
	if err != nil {
		return nil, nil, err
	}
	if len(answer.Errors) == 0 && (answer.Kind == nil || *answer.Kind != formula.Boolean) {
		kind := formula.Null
		if answer.Kind != nil {
			kind = *answer.Kind
		}
		answer.Errors = append(answer.Errors, notBoolean(request.Expression, kind))
	}
	answer.Valid = len(answer.Errors) == 0
	if !answer.Evaluated || !answer.Valid {
		return answer, nil, nil
	}
	matched := answer.Value == true
	return answer, &matched, nil
}

func (s *subject) path(key *string) string {
	if key == nil {
		return recordPath
	}
	switch known := s.find(*key); {
	case known == nil:
		return recordPath
	case known.System != nil:
		return *key
	}
	return fields.CustomPath(*key)
}

type rule struct {
	contract.Condition
	compiled *formula.Compiled
}

func (service) Evaluate(ctx context.Context, tx *database.Tx, write *record.Write, conditions []contract.Condition) ([]contract.Outcome, error) {
	subject, err := subjectOf(ctx, write.Entity.Type)
	if err != nil {
		return nil, err
	}
	var outcomes []contract.Outcome
	var rules []rule
	for _, wanted := range conditions {
		compiled, errors := condition(wanted.Expression, subject)
		if errors != nil {
			message := errors[0].Describe()
			outcomes = append(outcomes, contract.Outcome{ID: wanted.ID, Path: subject.path(wanted.Field), Error: &message})
			continue
		}
		rules = append(rules, rule{wanted, compiled})
	}
	if len(rules) == 0 {
		return outcomes, nil
	}
	values, err := planOf(subject).proposed(ctx, tx, write, rules)
	if err != nil {
		return nil, err
	}
	for _, checked := range rules {
		matched := checked.compiled.Expression.Evaluate(values) == true
		outcomes = append(outcomes, contract.Outcome{ID: checked.ID, Matched: &matched, Path: subject.path(checked.Field)})
	}
	return outcomes, nil
}

func (p *plan) proposed(ctx context.Context, tx *database.Tx, write *record.Write, rules []rule) (*formula.Values, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	zone, err := query.Zone(ctx)
	if err != nil {
		return nil, err
	}
	needed, aggregates := p.needed(), p.aggregates()
	for _, checked := range rules {
		maps.Copy(needed, checked.compiled.Fields)
		maps.Copy(aggregates, checked.compiled.Aggregates)
	}
	id, updating := write.Record.ID, write.Mode == record.Updating
	values := &formula.Values{Fields: map[string]any{}, Today: period.LocalDay(clock.Now(), zone)}
	reads := p.reads(needed)
	var missing []*fields.Resolved
	for _, known := range reads.system {
		if value, given := write.Values[known.Key]; given {
			values.Fields[known.Key] = fromProposed(known.Definition, value, zone)
		} else if updating {
			missing = append(missing, known)
		}
	}
	if len(missing) > 0 {
		rows, err := systemValues(ctx, tx, scope, p.entity, missing, []string{id})
		if err != nil {
			return nil, err
		}
		for place, known := range missing {
			if len(rows) > 0 && rows[0].cells[place] != nil {
				values.Fields[known.Key] = fromColumn(known.Definition, *rows[0].cells[place], zone)
			}
		}
	}
	stored, err := fields.Raw(ctx, tx, p.entity.Type, reads.custom, []string{id})
	if err != nil {
		return nil, err
	}
	for _, known := range reads.custom {
		values.Fields[known.Key] = fromStored(known, stored[id][known.Key], zone)
	}
	measured := measures{}
	if updating {
		if measured, err = p.measure(ctx, tx, scope, aggregates, []string{id}); err != nil {
			return nil, err
		}
	}
	values.Aggregates = measured.of(id)
	p.compute(values)
	return values, nil
}
