package approvals

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/approvals"
	"aphel/contracts/configuration"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/module"
	"aphel/portable"
	"aphel/query"
	"aphel/record"
)

func (d *draft) shape(ctx context.Context, problems *fault.Problems) (entity *record.Entity, shaped *policy, err error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, nil, err
	}
	shaped = &policy{RecordType: strings.TrimSpace(d.recordType)}
	entity = registry.Find(shaped.RecordType)
	if entity == nil {
		problems.Check("record_type", "must be a record type of the organization")
	}
	known, err := momentOf(ctx, d.moment)
	if err != nil {
		return nil, nil, err
	}
	switch {
	case known == nil:
		problems.Check("moment", "must be a known approval moment")
	case known.Moment == approvals.StageChange && entity != nil && entity.Field(stageField) == nil:
		problems.Check("moment", "stage_change is only available for record types with stages")
	case known.Moment != approvals.StageChange && !known.AppliesTo(shaped.RecordType):
		problems.Check("moment", string(known.Moment)+" is not available for this record type")
	}
	if known != nil {
		shaped.Moment = known.Moment
		if known.Target != approvals.PolicyTarget && filled(d.target) != nil {
			problems.Check("target_id", "must be empty for this moment")
		}
	}
	d.condition.check(d, shaped, problems)
	if d.dueHours != nil && (*d.dueHours < 1 || *d.dueHours > mostHours) {
		problems.Check("due_hours", fmt.Sprintf("must be between 1 and %d", mostHours))
	}
	if len(d.steps) == 0 || len(d.steps) > mostSteps {
		problems.Check("steps", fmt.Sprintf("must have between 1 and %d steps", mostSteps))
	}
	if len(d.locked) > mostLocked {
		problems.Check("locked_fields", fmt.Sprintf("must have at most %d fields", mostLocked))
	}
	return entity, shaped, nil
}

func (k conditionKind) check(d *draft, shaped *policy, problems *fault.Problems) {
	switch conditionKind(strings.TrimSpace(string(k))) {
	case always:
		shaped.ConditionKind = always
	case byFilter:
		if d.filter == nil {
			problems.Check("condition_filter", "is required when the condition is a filter")
			return
		}
		plain, err := portable.Plain(d.filter)
		if err == nil {
			shaped.Filter, err = query.ParseFilter(plain)
		}
		if err != nil {
			problems.Check("condition_filter", "must be a valid filter")
			return
		}
		shaped.ConditionKind = byFilter
	case byFormula:
		formula := filled(d.formula)
		switch {
		case formula == nil:
			problems.Check("condition_formula", "is required when the condition is a formula")
		case utf8.RuneCountInString(*formula) > longestFormula:
			problems.Check("condition_formula", fmt.Sprintf("must have at most %d characters", longestFormula))
		default:
			shaped.ConditionKind, shaped.Formula = byFormula, formula
		}
	default:
		problems.Check("condition_kind", "must be always, filter or formula")
	}
}

func (d *draft) build(ctx context.Context, base *policy, at time.Time) (*policy, error) {
	var problems fault.Problems
	key := strings.TrimSpace(d.key)
	if base == nil && !configuration.ValidKey(key) {
		problems.Check("key", "must be snake_case: lowercase letters, digits and single underscores, starting with a letter (max 64)")
	}
	name, description := strings.TrimSpace(d.name), filled(d.description)
	if name == "" || utf8.RuneCountInString(name) > longestName {
		problems.Check("name", fmt.Sprintf("must have between 1 and %d characters", longestName))
	}
	if description != nil && utf8.RuneCountInString(*description) > longestDescription {
		problems.Check("description", fmt.Sprintf("must have at most %d characters", longestDescription))
	}
	entity, built, err := d.shape(ctx, &problems)
	if err != nil {
		return nil, err
	}
	built.Name, built.Description, built.DueHours, built.Active, built.Locked = name, description, d.dueHours, d.active, []string{}
	for _, check := range []func(context.Context, *record.Entity, *policy, *fault.Problems) error{d.checkTarget, checkCondition, d.checkLocked, d.checkSteps} {
		if err := check(ctx, entity, built, &problems); err != nil {
			return nil, err
		}
	}
	if err := problems.Failure(invalidPolicy); err != nil {
		return nil, err
	}
	built.UpdatedAt = clock.Moment{Time: at}
	if base != nil {
		built.ID, built.Key, built.Version, built.Position, built.CreatedBy, built.CreatedAt = base.ID, base.Key, base.Version+1, base.Position, base.CreatedBy, base.CreatedAt
		return built, nil
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	built.ID, built.Key, built.Version, built.CreatedBy, built.CreatedAt = clock.NewID(), key, 1, actingUser(scope), built.UpdatedAt
	return built, nil
}

func (d *draft) checkTarget(ctx context.Context, _ *record.Entity, built *policy, problems *fault.Problems) error {
	if built.Moment != approvals.StageChange {
		return nil
	}
	id, valid := clock.ParseID(httpapi.Trimmed(d.target))
	if !valid {
		problems.Check("target_id", "must be the id of the stage that requires the approval")
		return nil
	}
	names, err := stageNames(ctx, []string{id})
	if err != nil {
		return err
	}
	if _, known := names[id]; !known {
		problems.Check("target_id", "must be a stage of a pipeline of the organization")
		return nil
	}
	built.TargetID = &id
	return nil
}

func checkCondition(ctx context.Context, entity *record.Entity, built *policy, problems *fault.Problems) error {
	if entity == nil {
		return nil
	}
	found, err := built.conditionProblems(ctx, entity)
	for _, problem := range found {
		field := "condition_formula"
		if built.ConditionKind == byFilter {
			rest, filtered := strings.CutPrefix(problem.Field, "filter")
			if field = "condition_filter" + rest; !filtered {
				field = "condition_filter." + problem.Field
			}
		}
		problems.Check(field, problem.Message)
	}
	return err
}

func (d *draft) checkLocked(ctx context.Context, entity *record.Entity, built *policy, problems *fault.Problems) error {
	if entity == nil {
		return nil
	}
	lockable, err := lockableFields(ctx, entity)
	if err != nil {
		return err
	}
	for index, written := range d.locked {
		field := strings.TrimSpace(written)
		if !slices.Contains(lockable, field) {
			problems.Check(fmt.Sprintf("locked_fields.%d", index), "must be a field of the record type")
		} else if !slices.Contains(built.Locked, field) {
			built.Locked = append(built.Locked, field)
		}
	}
	return nil
}

func (d *draft) checkSteps(ctx context.Context, entity *record.Entity, built *policy, problems *fault.Problems) error {
	for index, sent := range d.steps[:min(len(d.steps), mostSteps)] {
		path := fmt.Sprintf("steps.%d.", index)
		added := step{ID: clock.NewID(), Position: index, Name: filled(sent.Name), Kind: sent.Kind, Rule: anyone}
		set(&added.Rule, sent.Rule)
		if added.Name != nil && utf8.RuneCountInString(*added.Name) > longestName {
			problems.Check(path+"name", fmt.Sprintf("must have at most %d characters", longestName))
		}
		switch sent.Kind {
		case oneUser:
			known, err := found(ctx, activeUser, filled(sent.UserID))
			if err != nil {
				return err
			}
			if added.UserID = known; known == nil {
				problems.Check(path+"approver_user_id", "must be a member of the organization")
			}
		case aRole:
			var wanted *string
			if id, valid := clock.ParseID(httpapi.Trimmed(sent.RoleID)); valid {
				wanted = &id
			}
			known, err := found(ctx, roleExists, wanted)
			if err != nil {
				return err
			}
			if added.RoleID = known; known == nil {
				problems.Check(path+"approver_role_id", "must be a role of the organization")
			}
		default:
			if entity != nil && entity.OwnerColumn == "" {
				problems.Check(path+"approver_kind", "records of this type have no owner")
			}
		}
		built.Steps = append(built.Steps, added)
	}
	return nil
}

func found(ctx context.Context, exists func(context.Context, string) (bool, error), id *string) (*string, error) {
	if id == nil {
		return nil, nil
	}
	known, err := exists(ctx, *id)
	if err != nil || !known {
		return nil, err
	}
	return id, nil
}
