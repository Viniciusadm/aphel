package validation_rules

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/field"
	"aphel/payload"
	"aphel/portable"
)

const sectionKey = "validation_rules"

type packageLimit struct {
	_       payload.Strict
	Records uint32 `json:"max_records"`
	Minutes uint32 `json:"window_minutes"`
}

type packageRule struct {
	_          payload.Strict
	Key        string        `json:"key"`
	RecordType string        `json:"record_type"`
	Name       string        `json:"name"`
	Expression string        `json:"expression"`
	Message    string        `json:"message"`
	Field      *string       `json:"field,omitempty"`
	Timing     string        `json:"applies_on,default"`
	Limit      *packageLimit `json:"creation_limit,omitempty"`
	Active     bool          `json:"active,default"`
}

func (r *packageRule) Defaults() { r.Timing, r.Active = string(Always), true }

func (r *packageRule) limit() *Limit {
	if r.Limit == nil {
		return nil
	}
	return &Limit{r.Limit.Records, r.Limit.Minutes}
}

var section = &portable.Section[[]packageRule]{Name: sectionKey, Place: 190, Read: exported, Check: validateSection, Steps: steps}

func exported(ctx context.Context) (any, error) {
	known, err := stored(ctx, "")
	if err != nil || len(known) == 0 {
		return nil, err
	}
	written := make([]packageRule, len(known))
	for index, rule := range known {
		written[index] = packageRule{
			Key: rule.Key, RecordType: rule.RecordType, Name: rule.Name, Expression: rule.Expression, Message: rule.Message,
			Field: rule.Field, Timing: string(rule.Timing), Active: rule.Active,
		}
		if rule.Limit != nil {
			written[index].Limit = &packageLimit{Records: rule.Limit.Records, Minutes: rule.Limit.Minutes}
		}
	}
	return written, nil
}

func validateSection(ctx context.Context, _ *configuration.Package, content []packageRule, issues *portable.Issues) error {
	keys := map[string]bool{}
	for index := range content {
		rule, path := &content[index], strconv.Itoa(index)
		issues.Key(rule.Key, path+".key", keys)
		supported, err := validated(ctx, strings.TrimSpace(rule.RecordType))
		if err != nil {
			return err
		}
		if !supported {
			issues.Add(path+".record_type", "invalid_record_type", kindProblem)
		}
		if !between(strings.TrimSpace(rule.Name), longestName) {
			issues.Add(path+".name", "invalid_name", lengthProblem(longestName))
		}
		if !between(strings.TrimSpace(rule.Message), longestMessage) {
			issues.Add(path+".message", "invalid_message", lengthProblem(longestMessage))
		}
		if limit := rule.limit(); limit != nil && !limit.valid() {
			issues.Add(path+".creation_limit", "invalid_creation_limit", "max_records and window_minutes are out of range")
		}
		length := utf8.RuneCountInString(strings.TrimSpace(rule.Expression))
		if rule.Limit == nil && length == 0 || length > field.LongestFormula {
			issues.Add(path+".expression", "invalid_expression", lengthProblem(field.LongestFormula))
		}
		if !Timing(strings.TrimSpace(rule.Timing)).known() {
			issues.Add(path+".applies_on", "invalid_applies_on", timingProblem)
		}
	}
	return nil
}

func (r *Rule) snapshot() configuration.Snapshot {
	return configuration.Snapshot{
		{Name: "record_type", Value: r.RecordType}, {Name: "name", Value: r.Name}, {Name: "expression", Value: r.Expression}, {Name: "message", Value: r.Message},
		{Name: "field", Value: r.Field}, {Name: "applies_on", Value: r.Timing}, {Name: "creation_limit", Value: r.Limit}, {Name: "active", Value: r.Active},
	}
}

func (r *packageRule) onto(rule *Rule, userID *string) {
	rule.Name, rule.Expression, rule.Message = strings.TrimSpace(r.Name), strings.TrimSpace(r.Expression), strings.TrimSpace(r.Message)
	rule.Field, rule.Active, rule.UpdatedBy = filled(r.Field), r.Active, userID
	rule.limit(r.limit())
	rule.Timing = Timing(strings.TrimSpace(r.Timing))
	if !rule.Timing.known() {
		rule.Timing = Always
	}
	if rule.Limit != nil {
		rule.Timing = Creating
	}
}

func steps(ctx context.Context, _ *configuration.Package, content []packageRule, at time.Time) ([]portable.Step, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	existing, err := stored(ctx, "")
	if err != nil {
		return nil, err
	}
	known, next := map[string]*Rule{}, 0
	for index := range existing {
		known[existing[index].Key] = &existing[index]
		next = max(next, existing[index].Position+1)
	}
	planned := make([]portable.Step, len(content))
	for index := range content {
		entry := &content[index]
		item, current, kind := configuration.NewItem(sectionKey, ruleKind, entry.Key, strings.TrimSpace(entry.Name)), known[entry.Key], strings.TrimSpace(entry.RecordType)
		rule, write := &Rule{ID: clock.NewID(), Key: entry.Key, RecordType: kind, Position: next, CreatedBy: &scope.UserID}, rules.Insert
		if current != nil {
			copied := *current
			rule, write = &copied, rules.Update
		} else {
			next++
		}
		entry.onto(rule, &scope.UserID)
		switch {
		case current == nil:
			item = item.Created(rule.snapshot().New())
		case current.RecordType != kind:
			item = item.Conflicting(configuration.Diff(current.snapshot(), rule.snapshot()), "record_type_mismatch",
				fmt.Sprintf("the rule %s already exists for the record type %s", current.Key, current.RecordType), false)
		default:
			item = item.Compared(configuration.Diff(current.snapshot(), rule.snapshot()))
		}
		planned[index] = portable.Step{Item: item, ID: rule.ID, Write: func(ctx context.Context, tx *database.Tx, _ *configuration.Run) error {
			rules.Touch(rule, at, current == nil)
			return write(ctx, tx, rule)
		}}
	}
	return planned, nil
}
