package filling

import (
	"context"
	"strings"

	"aphel/access"
)

type Instruction struct {
	Type      string
	TypeLabel string
	Field     string
	Label     string
	Text      string
}

func InstructionsOf(ctx context.Context) ([]Instruction, error) {
	rules, err := enabledRules(ctx, "")
	if err != nil {
		return nil, err
	}
	labels, err := newLabels(ctx)
	if err != nil {
		return nil, err
	}
	var found []Instruction
	for _, rule := range rules {
		if strings.TrimSpace(rule.Instructions) == "" || labels.registry.Find(rule.Type) == nil {
			continue
		}
		label, err := labels.required(ctx, rule.Type, rule.Field)
		if err != nil {
			continue
		}
		if set := labels.sets[rule.Type]; set == nil || set.Active(rule.Field) == nil {
			continue
		}
		found = append(found, Instruction{rule.Type, labels.entity(rule.Type), rule.Field, label, rule.Instructions})
	}
	return found, nil
}

func ApprovedFor(ctx context.Context, limit int) ([]Example, error) {
	if access.Require(ctx, review) != nil {
		return nil, nil
	}
	found, _, err := listExamples(ctx, Approved, 0, limit)
	return found, err
}
