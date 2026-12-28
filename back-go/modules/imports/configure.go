package imports

import (
	"context"
	"fmt"
	"slices"

	"aphel/clock"
	"aphel/contracts/imports"
	"aphel/fault"
	"aphel/fields"
)

type configuration struct {
	Mapping []*string `json:"mapping"`
	Options struct {
		DuplicateKey       imports.DuplicateKey      `json:"duplicate_key"`
		DuplicateStrategy  imports.DuplicateStrategy `json:"duplicate_strategy"`
		CreateMissing      bool                      `json:"create_missing_references"`
		DistributionRuleID *string                   `json:"distribution_rule_id"`
	} `json:"options"`
}

func (c *configuration) options() imports.Options {
	sent := &c.Options
	return imports.Options{DuplicateKey: sent.DuplicateKey, DuplicateStrategy: sent.DuplicateStrategy, CreateMissing: sent.CreateMissing, DistributionRuleID: trimmed(sent.DistributionRuleID)}
}

func configure(ctx context.Context, id string, mapping []*string, options imports.Options) (*imports.Job, error) {
	found, err := owned(ctx, id)
	if err != nil {
		return nil, err
	}
	if found.Status != draft {
		return nil, notEditable()
	}
	known, err := surroundingsOf(ctx, found.RecordType)
	if err != nil {
		return nil, err
	}
	var problems fault.Problems
	if len(mapping) != len(found.Headers) {
		problems.Check("mapping", fmt.Sprintf("must have one entry per column (%d)", len(found.Headers)))
	}
	chosen := make([]*string, len(mapping))
	for index, written := range mapping {
		if chosen[index] = trimmed(written); chosen[index] != nil {
			known.checkColumn(index, *chosen[index], chosen[:index], &problems)
		}
	}
	if !supports(options.DuplicateKey, known.set.Entity) {
		problems.Check("options.duplicate_key", fmt.Sprintf("%s is not a duplicate key for %s records", options.DuplicateKey, found.RecordType))
	}
	if options.DistributionRuleID != nil {
		usable, err := ruleUsable(ctx, *options.DistributionRuleID, found.RecordType)
		if err != nil {
			return nil, err
		}
		if !usable {
			problems.Check("options.distribution_rule_id", "must be an active lead distribution rule for this record type")
		}
	}
	if len(problems) > 0 {
		return nil, fields.QueryFailure("invalid import mapping", problems)
	}
	found.Mapping, found.Options, found.UpdatedAt = chosen, options, clock.Moment{Time: clock.Now()}
	return known.view(found), saveJob(ctx, found)
}

func (s *surroundings) checkColumn(index int, key string, earlier []*string, problems *fault.Problems) {
	path := fmt.Sprintf("mapping.%d", index)
	field := s.set.Active(key)
	switch {
	case s.set.Hides(key):
		problems.Check(path, fields.NotAccessible)
	case field != nil && field.Access != fields.Editable:
		problems.Check(path, fields.IsReadOnly)
	case find(s.targets, key) == nil:
		problems.Check(path, "is not an importable field")
	case slices.ContainsFunc(earlier, func(other *string) bool { return other != nil && *other == key }):
		problems.Check(path, "is mapped to more than one column")
	}
}
