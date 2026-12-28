package flow

import (
	"strings"
	"time"

	"aphel/clock"
	"aphel/contracts/automation"
	"aphel/field"
	"aphel/fields"
	"aphel/period"
	"aphel/query"
)

func trimmed(text string) string { return strings.TrimSpace(text) }

type DueValue struct {
	Field string
	Value string
	At    time.Time
}

func timeOf(due *automation.Due) time.Duration {
	if due.At == nil {
		return 0
	}
	return *due.At
}

func windowOf(due *automation.Due, key string, set *fields.Set, from, to time.Time, zone *time.Location) *query.Filter {
	known := set.Find(key)
	if known == nil {
		return nil
	}
	between := func(first, last string) *query.Filter {
		return query.And(*query.Where(key, query.Gte, first), *query.Where(key, query.Lte, last))
	}
	from, to = from.Add(-due.Offset), to.Add(-due.Offset)
	switch known.Type {
	case field.DateTime:
		return between(clock.Micros(from), clock.Micros(to))
	case field.Date:
		first, last := period.LocalDay(from, zone), period.LocalDay(to, zone)
		if localInstant(last, timeOf(due), zone).After(to) {
			last = last.AddDate(0, 0, -1)
		}
		if localInstant(first, timeOf(due), zone).Before(from) {
			first = first.AddDate(0, 0, 1)
		}
		if !first.After(last) {
			return between(first.Format(dayFormat), last.Format(dayFormat))
		}
	}
	return nil
}

func Window(due *automation.Due, set *fields.Set, from, to time.Time, zone *time.Location) *query.Filter {
	if set.Find(due.Field) == nil {
		return nil
	}
	primary := windowOf(due, due.Field, set, from, to, zone)
	if due.Fallback == "" {
		return primary
	}
	if set.Find(due.Fallback) == nil {
		return nil
	}
	secondary := windowOf(due, due.Fallback, set, from, to, zone)
	if secondary == nil {
		return primary
	}
	secondary = query.And(*query.Where(due.Field, query.IsEmpty, nil), *secondary)
	if primary == nil {
		return secondary
	}
	return query.Or(*primary, *secondary)
}

func ValueDue(due *automation.Due, data map[string]any, set *fields.Set, zone *time.Location) *DueValue {
	text, _ := stored(data, set, due.Field)
	if found := valueOf(due, due.Field, data, set, zone); found != nil {
		return found
	}
	if due.Fallback == "" || text != "" {
		return nil
	}
	return valueOf(due, due.Fallback, data, set, zone)
}

func valueOf(due *automation.Due, key string, data map[string]any, set *fields.Set, zone *time.Location) *DueValue {
	text, known := stored(data, set, key)
	if known == nil || text == "" {
		return nil
	}
	at := instantOf(text, known.Type, timeOf(due), zone)
	if at == nil {
		return nil
	}
	return &DueValue{Field: key, Value: text, At: at.Add(due.Offset)}
}

func Occasion(due *automation.Due, data map[string]any, set *fields.Set, value *DueValue) string {
	if due.KeyField == "" {
		return value.Value
	}
	text, _ := stored(data, set, due.KeyField)
	return text
}
