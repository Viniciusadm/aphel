package automations

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"aphel/access"
	"aphel/contracts/automation"
	"aphel/fault"
	"aphel/fields"
	"aphel/module"
	"aphel/modules/automations/flow"
	"aphel/payload"
	"aphel/query"
	"aphel/record"
)

const anyRecord = "00000000-0000-0000-0000-000000000000"

type validation struct {
	entity   *record.Entity
	fields   *fields.Set
	scope    *access.Scope
	problems fault.Problems
}

func subjectOf(ctx context.Context, kind string) (entity *record.Entity, problem string, err error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, "", err
	}
	declared, known := app.Entity(kind)
	if !app.Custom(kind) && (!known || !automation.Automatable(declared)) {
		return nil, "must be a record type that supports automations", nil
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, "", err
	}
	if entity = registry.Find(kind); entity == nil {
		return nil, "is not available in this organization", nil
	}
	return entity, "", nil
}

func validate(ctx context.Context, checked *Automation, publishing bool) (fault.Problems, error) {
	entity, problem, err := subjectOf(ctx, checked.RecordType)
	if err != nil {
		return nil, err
	}
	if entity == nil {
		return fault.Problems{{Field: "record_type", Message: problem}}, nil
	}
	v := &validation{entity: entity}
	if v.fields, err = fields.Visible(ctx, entity); err != nil {
		return nil, err
	}
	if v.scope, err = access.From(ctx); err != nil {
		return nil, err
	}
	if err := v.trigger(ctx, &checked.Trigger); err != nil {
		return nil, err
	}
	definition := &checked.Definition
	written, err := payload.Encode(definition)
	if err != nil {
		return nil, err
	}
	if len(written) > flow.LargestSize {
		v.problems.Check("definition", fmt.Sprintf("must have at most %d bytes", flow.LargestSize))
		return v.problems, nil
	}
	if broken := definition.StructureProblems(); len(broken) > 0 {
		return append(v.problems, broken...), nil
	}
	if publishing && !definition.Acts() {
		v.problems.Check("definition.steps", "must have at least one action to be published")
	}
	definition.WaitProblems(v.fields, &v.problems)
	for _, placed := range definition.Filters() {
		flow.TriggerProblems(placed.Filter, placed.Path, &v.problems)
		if rest := flow.RecordPart(placed.Filter); rest != nil {
			if err := v.filter(ctx, placed.Path, rest); err != nil {
				return nil, err
			}
		}
	}
	return v.problems, v.actions(ctx, definition, publishing)
}

func (v *validation) filter(ctx context.Context, path string, filter *query.Filter) error {
	if err := v.scope.Require(v.entity.Read); err != nil {
		return err
	}
	_, err := query.Prepare(ctx, v.entity, &query.Query{Filter: query.And(*filter, *query.Where("id", query.Eq, anyRecord)), Archived: query.WithArchived, Limit: 1})
	if err == nil {
		return nil
	}
	found := fault.From(err).Fields
	if len(found) == 0 {
		return err
	}
	for _, problem := range found {
		rest := strings.TrimLeft(strings.TrimPrefix(problem.Field, "filter"), ".")
		at := path
		if rest != "" {
			at += "." + rest
		}
		v.problems.Check(at, problem.Message)
	}
	return nil
}

func (v *validation) trigger(ctx context.Context, spec *automation.TriggerSpec) error {
	triggers, err := automation.Triggers(ctx)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(triggers, func(known *automation.Trigger) bool { return known.Key == spec.Type })
	if at < 0 {
		v.problems.Check("trigger.type", "is not a known trigger")
		return nil
	}
	known := triggers[at]
	if known.Supports != nil && !known.Supports(v.entity) {
		v.problems.Check("trigger.type", fmt.Sprintf("cannot be used on %s records", v.entity.Type))
		return nil
	}
	if known.Check != nil {
		v.problems = append(v.problems, known.Check(spec, v.fields)...)
	}
	if known.Filters != nil {
		for _, placed := range known.Filters(spec) {
			if slices.ContainsFunc(v.problems, func(problem fault.Violation) bool { return strings.HasPrefix(problem.Field, placed.Path) }) {
				continue
			}
			if flow.UsesTrigger(placed.Filter) {
				v.problems.Check(placed.Path, "trigger.* fields cannot be used in this filter")
			} else if err := v.filter(ctx, placed.Path, placed.Filter); err != nil {
				return err
			}
		}
	}
	if known.References == nil {
		return nil
	}
	for _, reference := range known.References(spec) {
		checked := automation.Validation{Path: reference.Path}
		if err := checked.Reference(ctx, "", reference.Kind, reference.ID); err != nil {
			return err
		}
		v.problems = append(v.problems, checked.Problems...)
	}
	return nil
}

func (v *validation) actions(ctx context.Context, definition *flow.Definition, publishing bool) error {
	known, err := automation.Actions(ctx)
	if err != nil {
		return err
	}
	for index := range definition.Steps {
		step, path := &definition.Steps[index], flow.StepPath(index)
		if step.Kind != flow.Action {
			continue
		}
		action := actionOf(known, step)
		if action == nil {
			v.problems.Check(path+".action", "is not a known action")
			continue
		}
		if action.Supports != nil && !action.Supports(v.entity) {
			v.problems.Check(path+".action", fmt.Sprintf("cannot be used on %s records", v.entity.Type))
			continue
		}
		flow.TemplateProblems(v.fields, step.Config, path+".config", &v.problems)
		if err := v.config(ctx, action, step, path+".config"); err != nil {
			return err
		}
		if !publishing {
			continue
		}
		permissions, err := needed(ctx, action, v.entity, step.Settings())
		if err != nil {
			return err
		}
		for _, permission := range permissions {
			if v.scope.Require(permission) != nil {
				v.problems.Check(path+".action", fmt.Sprintf("requires the permission %s that you do not have", permission))
			}
		}
	}
	return nil
}

func (v *validation) config(ctx context.Context, action *automation.Action, step *flow.Step, path string) error {
	checked := &automation.Validation{Entity: v.entity, Fields: v.fields, Path: path}
	config := step.Settings()
	if config == nil {
		checked.Problem("", "must be an object")
	} else if action.Check != nil {
		if err := action.Check(ctx, checked, config); err != nil {
			return err
		}
	}
	v.problems = append(v.problems, checked.Problems...)
	return nil
}
