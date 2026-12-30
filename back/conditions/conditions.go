package conditions

import (
	"slices"
	"strings"
	"time"

	"aphel/field"
	"aphel/fields"
	"aphel/period"
	"aphel/query"
	"aphel/record"
)

type Context struct {
	Now    time.Time
	Zone   *time.Location
	UserID string
	Types  map[string]field.Type
}

func TypesOf(set *fields.Set) map[string]field.Type {
	types := make(map[string]field.Type, len(set.Fields))
	for index := range set.Fields {
		if known := &set.Fields[index]; known.Definition.Active {
			types[known.Key] = known.Type
		}
	}
	return types
}

func (c *Context) Matches(filter *query.Filter, values record.Values) bool {
	matches := func(child query.Filter) bool { return c.Matches(&child, values) }
	switch {
	case filter.Related != "":
		return false
	case filter.Op == "or":
		return len(filter.Conditions) == 0 || slices.ContainsFunc(filter.Conditions, matches)
	case filter.Op != "":
		return !slices.ContainsFunc(filter.Conditions, func(child query.Filter) bool { return !matches(child) })
	}
	return c.leaf(filter, values)
}

func HasValue(value any) bool { return !field.Empty(value) }

var opposites = map[query.Operator]query.Operator{
	query.Neq: query.Eq, query.NotContains: query.Contains, query.NotIn: query.In, query.IsEmpty: query.IsNotEmpty,
}

func (c *Context) leaf(condition *query.Filter, values record.Values) bool {
	kind, typed := c.Types[condition.Field]
	value, given := values[condition.Field]
	if !typed || !given {
		return false
	}
	if kind == field.Checkbox && (condition.Operator == query.Eq || condition.Operator == query.Neq) {
		expected, ok := condition.Value.(bool)
		return ok && ((value == true) == expected) == (condition.Operator == query.Eq)
	}
	operator, negated := opposites[condition.Operator]
	if !negated {
		operator = condition.Operator
	}
	return (HasValue(value) && c.test(operator, kind, value, condition.Value)) != negated
}

func (c *Context) test(operator query.Operator, kind field.Type, value, operand any) bool {
	atLeast := func(low any) bool { order, known := c.compare(kind, value, low); return known && order >= 0 }
	atMost := func(high any) bool { order, known := c.compare(kind, value, high); return known && order <= 0 }
	switch operator {
	case query.IsNotEmpty:
		return true
	case query.Eq:
		return c.equal(kind, value, operand)
	case query.In:
		items, _ := operand.([]any)
		return slices.ContainsFunc(items, func(item any) bool { return c.equal(kind, value, item) })
	case query.Contains:
		return written(kind, value, operand, strings.Contains)
	case query.StartsWith:
		return written(kind, value, operand, strings.HasPrefix)
	case query.Gt:
		order, known := c.compare(kind, value, operand)
		return known && order > 0
	case query.Gte:
		return atLeast(operand)
	case query.Lt:
		order, known := c.compare(kind, value, operand)
		return known && order < 0
	case query.Lte:
		return atMost(operand)
	case query.Between:
		pair, _ := operand.([]any)
		return len(pair) == 2 && atLeast(pair[0]) && atMost(pair[1])
	}
	return c.during(operator, kind, value, operand)
}

func (c *Context) during(operator query.Operator, kind field.Type, value, operand any) bool {
	from, until, known := query.DaysOfPeriod(operator, c.Now, c.Zone)
	if !known {
		days, ok := whole(operand)
		if !ok || days < 0 {
			return false
		}
		today := period.LocalDay(c.Now, c.Zone)
		switch operator {
		case query.WithinLastDays:
			from, until = today.AddDate(0, 0, -days), today.AddDate(0, 0, 1)
		case query.WithinNextDays:
			from, until = today, today.AddDate(0, 0, days+1)
		case query.OlderThanDays:
			until = today.AddDate(0, 0, -days)
		default:
			return false
		}
	}
	day, ok := c.localDay(kind, value)
	return ok && !day.Before(from) && day.Before(until)
}

func (c *Context) equal(kind field.Type, value, operand any) bool {
	if items, several := value.([]any); several {
		return slices.ContainsFunc(items, func(item any) bool { return c.equal(kind, item, operand) })
	}
	switch kind {
	case field.Number, field.Currency, field.Date, field.DateTime:
		order, known := c.compare(kind, value, operand)
		return known && order == 0
	case field.Phone:
		left, right := digits(value), digits(operand)
		return left != "" && right != "" && samePhone(left, right)
	case field.User:
		if wanted, ok := operand.(string); ok && strings.TrimSpace(wanted) == query.CurrentUser {
			operand = c.UserID
		}
	}
	left, known := folded(value)
	right, expected := folded(operand)
	return known && expected && left == right
}
