package validation_rules

import (
	"context"
	"log/slog"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/formulas"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/record"
)

func broken(problems fault.Problems) error {
	if len(problems) == 0 {
		return nil
	}
	refused := fault.Fields("the record breaks validation rules", problems...)
	refused.Code = codeFailed
	return refused
}

func counted(ctx context.Context, write *record.Write) (userID string, counts bool, err error) {
	scope, err := access.From(ctx)
	if err != nil {
		return "", false, err
	}
	return scope.UserID, write.Mode == record.Creating && !scope.IsSystem() && scope.Service == nil, nil
}

func subjectOf(ctx context.Context, entity *record.Entity) bool {
	app, err := module.From(ctx)
	return entity.Has(subject) || err == nil && app.Custom(entity.Type)
}

func check(ctx context.Context, tx *database.Tx, write *record.Write) error {
	if !subjectOf(ctx, write.Entity) {
		return nil
	}
	active, err := activeOf(ctx, tx, write.Entity.Type)
	if err != nil {
		return err
	}
	var limits, rules []Rule
	for _, rule := range active {
		if !rule.Timing.applies(write.Mode) {
			continue
		}
		if rule.Limit != nil {
			limits = append(limits, rule)
		} else {
			rules = append(rules, rule)
		}
	}
	if err := checkLimits(ctx, tx, write, limits); err != nil || len(rules) == 0 {
		return err
	}
	return checkConditions(ctx, tx, write, rules)
}

func checkLimits(ctx context.Context, tx *database.Tx, write *record.Write, limits []Rule) error {
	userID, counts, err := counted(ctx, write)
	if err != nil || !counts || len(limits) == 0 {
		return err
	}
	now, since := clock.Now(), make([]time.Time, len(limits))
	for index := range limits {
		since[index] = now.Add(-time.Duration(limits[index].Limit.Minutes) * time.Minute)
	}
	created, err := createdSince(ctx, tx, write.Entity.Type, userID, since)
	if err != nil {
		return err
	}
	var problems fault.Problems
	for index := range limits {
		if created[index] >= int(limits[index].Limit.Records) {
			problems.Check("record", limits[index].Message)
		}
	}
	return broken(problems)
}

func checkConditions(ctx context.Context, tx *database.Tx, write *record.Write, rules []Rule) error {
	engine, err := formulas.ProspectiveOf(ctx)
	if err != nil {
		return err
	}
	conditions := make([]formulas.Condition, len(rules))
	known := make(map[string]*Rule, len(rules))
	for index := range rules {
		conditions[index] = formulas.Condition{ID: rules[index].ID, Expression: rules[index].Expression, Field: rules[index].Field}
		known[rules[index].ID] = &rules[index]
	}
	outcomes, err := engine.Evaluate(ctx, tx, write, conditions)
	if err != nil {
		return err
	}
	var problems fault.Problems
	for _, outcome := range outcomes {
		rule := known[outcome.ID]
		switch {
		case rule == nil:
		case outcome.Matched == nil:
			slog.WarnContext(ctx, "validation rule skipped because its condition no longer compiles", "rule", rule.Key, "record_type", write.Entity.Type, "error", outcome.Error)
		case *outcome.Matched:
			problems.Check(outcome.Path, rule.Message)
		}
	}
	return broken(problems)
}

func countCreation(ctx context.Context, tx *database.Tx, write *record.Write) error {
	userID, counts, err := counted(ctx, write)
	if err != nil || !counts || !subjectOf(ctx, write.Entity) {
		return err
	}
	active, err := activeOf(ctx, tx, write.Entity.Type)
	if err != nil {
		return err
	}
	var longest uint32
	for _, rule := range active {
		if rule.Limit != nil {
			longest = max(longest, rule.Limit.Minutes)
		}
	}
	if longest == 0 {
		return nil
	}
	now := clock.Now()
	return addCreation(ctx, tx, write.Entity.Type, userID, now, now.Add(-time.Duration(longest)*time.Minute))
}
