package formulas

import (
	"context"
	"fmt"

	contract "aphel/contracts/formulas"
	"aphel/fault"
	"aphel/field"
	"aphel/formula"
	"aphel/jobs"
	"aphel/module"
	"aphel/record"
)

const mostErrors = 5

type service struct{}

func (service) Recalculation(recordType string) jobs.Job {
	return recalculation{recordType, true, 0}.job()
}

func fits(kind formula.Kind, result field.Type) bool {
	switch {
	case kind == formula.Null || result == field.Text:
		return true
	case result == field.Checkbox:
		return kind == formula.Boolean
	}
	return kindOf(result) == kind
}

func resultName(result field.Type) string {
	if result == field.Checkbox {
		return string(formula.Boolean)
	}
	return string(result)
}

func unfit(kind formula.Kind, result field.Type) string {
	return fmt.Sprintf("the expression results in %s and cannot be stored as %s", kind, resultName(result))
}

func described(errors []*formula.Error) []string {
	var found []string
	for _, problem := range errors[:min(len(errors), mostErrors)] {
		found = append(found, problem.Describe())
	}
	return found
}

type verdict struct {
	expression []string
	result     string
	cycle      []node
}

func (w *workspace) examine(ctx context.Context, entity *record.Entity, known *field.Definition) (found verdict, err error) {
	subject, err := w.subject(ctx, entity)
	if err != nil {
		return found, err
	}
	compiled, errors := formula.Compile(known.Config.Expression, subject)
	if errors != nil {
		found.expression = described(errors)
		return found, nil
	}
	if !fits(compiled.Kind, known.Config.Result) {
		found.result = unfit(compiled.Kind, known.Config.Result)
		return found, nil
	}
	found.cycle, err = w.cycle(ctx, node{entity.Type, known.Key})
	return found, err
}

func definitionProblems(ctx context.Context, registry *record.Registry, known *field.Definition) (problems fault.Problems, err error) {
	if !known.IsFormula() {
		return nil, nil
	}
	entity, err := registry.Require(known.RecordType)
	if err != nil {
		return nil, err
	}
	workspace, err := newWorkspace(ctx, known)
	if err != nil {
		return nil, err
	}
	found, err := workspace.examine(ctx, entity, known)
	if err != nil {
		return nil, err
	}
	for _, problem := range found.expression {
		problems.Check("config.expression", problem)
	}
	problems.Check("config.result_type", found.result)
	if found.cycle != nil {
		refused := fault.Field("the formula depends on itself through other formulas", "config.expression", labels(found.cycle))
		refused.Code = formula.CodeCycle
		return nil, refused
	}
	return problems, nil
}

func (service) Issues(ctx context.Context, projected []contract.Projected) ([]contract.Issue, error) {
	replaced := make([]*field.Definition, len(projected))
	for index := range projected {
		replaced[index] = projected[index].Field
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	workspace, err := newWorkspace(ctx, replaced...)
	if err != nil {
		return nil, err
	}
	var issues []contract.Issue
	for _, wanted := range projected {
		if !wanted.Field.IsFormula() {
			continue
		}
		entity, err := registry.Require(wanted.Field.RecordType)
		if err != nil {
			return nil, err
		}
		found, err := workspace.examine(ctx, entity, wanted.Field)
		if err != nil {
			return nil, err
		}
		for _, problem := range found.expression {
			issues = append(issues, contract.Issue{Index: wanted.Index, Property: "expression", Code: "invalid_formula", Message: problem})
		}
		if found.result != "" {
			issues = append(issues, contract.Issue{Index: wanted.Index, Property: "result_type", Code: "invalid_formula", Message: found.result})
		}
		if found.cycle != nil {
			issues = append(issues, contract.Issue{Index: wanted.Index, Property: "expression", Code: formula.CodeCycle, Message: "the formula depends on itself: " + labels(found.cycle)})
		}
	}
	return issues, nil
}

func predicate(ctx context.Context, known *field.Definition) (*subject, error) {
	if !known.IsFormula() {
		return nil, fault.New(fault.Validation, "", "a formula predicate requires an expression")
	}
	workspace, err := newWorkspace(ctx, known)
	if err != nil {
		return nil, err
	}
	entity, err := workspace.registry.Require(known.RecordType)
	if err != nil {
		return nil, err
	}
	return workspace.subject(ctx, entity)
}

func (service) Violations(ctx context.Context, known *field.Definition) ([]string, error) {
	subject, err := predicate(ctx, known)
	if err != nil {
		return nil, err
	}
	compiled, errors := formula.Compile(known.Config.Expression, subject)
	if errors != nil {
		found := make([]string, len(errors))
		for index, problem := range errors {
			found[index] = problem.Describe()
		}
		return found, nil
	}
	if compiled.Kind != formula.Boolean {
		return []string{"must result in a boolean (true or false)"}, nil
	}
	return nil, nil
}

func (service) Matches(ctx context.Context, known *field.Definition, id string) (bool, error) {
	subject, err := predicate(ctx, known)
	if err != nil {
		return false, err
	}
	if _, errors := formula.Compile(known.Config.Expression, subject); errors != nil {
		return false, nil
	}
	found, err := planOf(subject).evaluate(ctx, []string{id})
	return found[id].results[known.ID] == true, err
}
