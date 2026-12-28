package flow

import (
	"fmt"
	"strings"
	"time"

	"aphel/conditions"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/query"
	"aphel/record"
)

const triggerPrefix = "trigger."

func RecordPart(filter *query.Filter) *query.Filter {
	if filter.Op == "" {
		if strings.HasPrefix(filter.Field, triggerPrefix) {
			return nil
		}
		return filter
	}
	group := &query.Filter{Op: filter.Op}
	for index := range filter.Conditions {
		if kept := RecordPart(&filter.Conditions[index]); kept != nil {
			group.Conditions = append(group.Conditions, *kept)
		}
	}
	if len(group.Conditions) == 0 {
		return nil
	}
	return group
}

func UsesTrigger(filter *query.Filter) bool {
	if filter.Op == "" {
		return strings.HasPrefix(filter.Field, triggerPrefix)
	}
	for index := range filter.Conditions {
		if UsesTrigger(&filter.Conditions[index]) {
			return true
		}
	}
	return len(filter.Conditions) == 0
}

func TriggerProblems(filter *query.Filter, path string, problems *fault.Problems) {
	for index := range filter.Conditions {
		TriggerProblems(&filter.Conditions[index], fmt.Sprintf("%s.conditions.%d", path, index), problems)
	}
	if rest, ok := strings.CutPrefix(filter.Field, triggerPrefix); ok {
		head, _, _ := strings.Cut(rest, ".")
		problems.Check(path+".field", triggerProblem(head))
	}
}

type Evaluation struct {
	Trigger map[string]any
	Fields  *fields.Set
	Now     time.Time
	Zone    *time.Location
	UserID  string
}

func (e *Evaluation) Remaining(filter *query.Filter) (rest *query.Filter, result bool) {
	if filter.Op == "" {
		if path, ok := strings.CutPrefix(filter.Field, triggerPrefix); ok {
			return nil, e.matches(filter, strings.Split(path, "."))
		}
		return filter, false
	}
	decisive := filter.Op == "or"
	var remaining []query.Filter
	for index := range filter.Conditions {
		rest, result := e.Remaining(&filter.Conditions[index])
		if rest != nil {
			remaining = append(remaining, *rest)
		} else if result == decisive {
			return nil, decisive
		}
	}
	switch len(remaining) {
	case 0:
		return nil, !decisive || len(filter.Conditions) == 0
	case 1:
		return &remaining[0], false
	}
	return &query.Filter{Op: filter.Op, Conditions: remaining}, false
}

func (e *Evaluation) matches(condition *query.Filter, path []string) bool {
	kind := field.Text
	if len(path) == 2 && path[0] == "previous" {
		if known := e.Fields.Find(path[1]); known != nil {
			kind = known.Type
		}
	} else if len(path) == 1 && path[0] == "occurred_at" {
		kind = field.DateTime
	}
	known := conditions.Context{Now: e.Now, Zone: e.Zone, UserID: e.UserID, Types: map[string]field.Type{condition.Field: kind}}
	return known.Matches(condition, record.Values{condition.Field: lookup(e.Trigger, path)})
}
