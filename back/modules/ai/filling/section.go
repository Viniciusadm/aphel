package filling

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/payload"
)

const (
	sectionKey       = "ai_field_rules"
	ruleItem         = "ai_field_rule"
	mostPackageRules = 300
)

type packageRule struct {
	_            payload.Strict
	Type         string  `json:"record_type"`
	Field        string  `json:"field"`
	Kind         string  `json:"kind"`
	Instructions *string `json:"instructions,omitempty"`
	Threshold    uint8   `json:"threshold"`
	Enabled      bool    `json:"enabled,default"`
}

func (r *packageRule) Defaults() { r.Enabled = true }

func (r *packageRule) key() string { return r.Type + "." + r.Field }

func (r *packageRule) input() *ruleInput {
	return &ruleInput{Type: r.Type, Field: r.Field, Kind: r.Kind, Instructions: written(r.Instructions), Threshold: r.Threshold, Enabled: r.Enabled}
}

func (r *storedRule) properties() configuration.Snapshot {
	return configuration.Snapshot{{Name: "kind", Value: r.Kind}, {Name: "instructions", Value: r.Instructions}, {Name: "threshold", Value: r.Threshold}, {Name: "enabled", Value: r.Enabled}}
}

type section struct{}

func (section) Key() string { return sectionKey }

func (section) Order() int { return 50 }

func (section) Export(ctx context.Context) (any, error) {
	stored, err := storedRules(ctx, "")
	if err != nil || len(stored) == 0 {
		return nil, err
	}
	rules := make([]packageRule, len(stored))
	for index, rule := range stored {
		rules[index] = packageRule{Type: rule.Type, Field: rule.Field, Kind: rule.Kind, Instructions: rule.Instructions, Threshold: uint8(rule.Threshold), Enabled: rule.Enabled}
	}
	return rules, nil
}

func (section) Validate(ctx context.Context, _ *configuration.Package, content any) ([]configuration.Issue, error) {
	written, issue := configuration.ParseSection[[]packageRule](content)
	if issue != nil {
		return []configuration.Issue{*issue}, nil
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	var issues []configuration.Issue
	if len(written) > mostPackageRules {
		issues = append(issues, configuration.Issue{Code: "too_many_rules", Message: fmt.Sprintf("a package can have at most %d AI field rules", mostPackageRules)})
	}
	seen := map[string]bool{}
	for index := range written {
		entry, path := &written[index], strconv.Itoa(index)
		switch {
		case seen[entry.key()]:
			issues = append(issues, configuration.Issue{Path: path + ".field", Code: "duplicated_rule", Message: "this field has more than one rule"})
			continue
		case registry.Find(entry.Type) == nil:
			seen[entry.key()] = true
			issues = append(issues, configuration.Issue{Path: path + ".record_type", Code: "unknown_record_type", Message: "choose a record type that exists"})
			continue
		}
		seen[entry.key()] = true
		_, set, err := fieldsOf(ctx, entry.Type)
		if err != nil {
			return nil, err
		}
		if err := entry.input().check(registry, set); err != nil {
			problem := fault.From(err).Fields[0]
			issues = append(issues, configuration.Issue{Path: path, Code: "invalid_rule", Message: problem.Field + ": " + problem.Message})
		}
	}
	return issues, nil
}

type plannedRule struct {
	item configuration.Item
	rule *storedRule
}

func reconcile(ctx context.Context, content any) ([]plannedRule, error) {
	written, issue := configuration.ParseSection[[]packageRule](content)
	if issue != nil {
		return nil, fault.New(fault.Validation, "", issue.Message)
	}
	stored, err := storedRules(ctx, "")
	if err != nil {
		return nil, err
	}
	planned := make([]plannedRule, len(written))
	for index := range written {
		entry := &written[index]
		rule := entry.input().stored(clock.NewID())
		item := configuration.NewItem(sectionKey, ruleItem, entry.key(), entry.key())
		position := slices.IndexFunc(stored, func(known storedRule) bool { return known.Type == entry.Type && known.Field == entry.Field })
		if position < 0 {
			item = item.Created(rule.properties().New())
		} else {
			rule.ID = stored[position].ID
			item = item.Compared(configuration.Diff(stored[position].properties(), rule.properties()))
		}
		planned[index] = plannedRule{item, rule}
	}
	return planned, nil
}

func (section) Plan(ctx context.Context, _ *configuration.Package, content any) ([]configuration.Item, error) {
	planned, err := reconcile(ctx, content)
	return configuration.ItemsOf(planned, func(plan *plannedRule) configuration.Item { return plan.item }), err
}

func (section) Apply(ctx context.Context, tx *database.Tx, run *configuration.Run) error {
	planned, err := reconcile(ctx, run.Content)
	if err != nil {
		return err
	}
	for index := range planned {
		if run.Decisions.Executes(&planned[index].item) {
			if err := keepRule(ctx, tx, planned[index].rule); err != nil {
				return err
			}
		}
	}
	return nil
}
