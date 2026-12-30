package query

import (
	"strings"
	"time"

	"aphel/field"
	"aphel/fields"
)

var signs = map[Operator]string{Eq: "=", Neq: "=", Gt: ">", Gte: ">=", Lt: "<", Lte: "<="}

func (r *resolver) test(known *fields.Resolved, operator Operator, value any) (tested test, negated bool, err error) {
	switch operator.Operand() {
	case NoOperand:
		if value != nil {
			return nil, false, field.Problem(omitted(operator))
		}
		tested, negated = r.plain(known, operator)
		return tested, negated, nil
	case DaysOf:
		tested, err = r.relative(known.Type, operator, value)
		return tested, false, err
	case ListOf:
		tested, err = r.list(known, value)
		return tested, operator == NotIn, err
	case PairOf:
		tested, err = r.pair(known, value)
		return tested, false, err
	}
	switch operator {
	case Contains, NotContains, StartsWith:
		written, err := nonEmpty(value)
		pattern := escaping.Replace(written) + "%"
		if operator != StartsWith {
			pattern = "%" + pattern
		}
		return like(pattern), operator == NotContains, err
	case InGroup:
		root, problem := singleID(value)
		if problem != "" {
			return nil, false, field.Problem(problem)
		}
		return descending(grouped(r.registry, known.Definition), root), false, nil
	}
	return r.compared(known, operator, value)
}

func (r *resolver) plain(known *fields.Resolved, operator Operator) (tested test, negated bool) {
	if operator == IsEmpty || operator == IsNotEmpty {
		if known.Custom() {
			return nil, operator == IsEmpty
		}
		return filled(known.Type), operator == IsEmpty
	}
	from, until := r.calendar.span(operator)
	return r.calendar.days(known.Type, &from, &until), false
}

func (r *resolver) relative(kind field.Type, operator Operator, value any) (test, error) {
	days, err := daysOf(value)
	if err != nil {
		return nil, err
	}
	today := r.calendar.today()
	tomorrow, past, next := today.AddDate(0, 0, 1), today.AddDate(0, 0, -days), today.AddDate(0, 0, days+1)
	switch operator {
	case WithinLastDays:
		return r.calendar.days(kind, &past, &tomorrow), nil
	case WithinNextDays:
		return r.calendar.days(kind, &today, &next), nil
	case OlderThanDays:
		return r.calendar.days(kind, nil, &past), nil
	}
	return recurring(today, next, r.calendar.offset(kind)), nil
}

func (r *resolver) list(known *fields.Resolved, value any) (test, error) {
	items, err := listOf(value, "must be a list of values")
	if err != nil {
		return nil, err
	}
	values := make([]any, len(items))
	for index, item := range items {
		if values[index], err = r.operand(known, item); err != nil {
			return nil, err
		}
	}
	switch {
	case known.Custom():
		return among(values), nil
	case known.Type == field.References:
		return overlapping(values), nil
	case known.Type == field.MultiSelect:
		return containing(values), nil
	}
	return among(values), nil
}

func (r *resolver) pair(known *fields.Resolved, value any) (test, error) {
	items, _ := value.([]any)
	if len(items) != 2 {
		return nil, field.Problem("must be a list with two values")
	}
	if known.Type == field.DateTime {
		low, lowDay := dayOf(items[0])
		high, highDay := dayOf(items[1])
		if lowDay != highDay {
			return nil, field.Problem("both values must be dates or both must be date-times")
		}
		if lowDay {
			until := high.AddDate(0, 0, 1)
			return r.calendar.days(known.Type, &low, &until), nil
		}
	}
	low, err := r.operand(known, items[0])
	if err != nil {
		return nil, err
	}
	high, err := r.operand(known, items[1])
	return between(low, high), err
}

func (r *resolver) compared(known *fields.Resolved, operator Operator, value any) (test, bool, error) {
	if known.Type == field.Checkbox {
		checked, err := flagOf(value)
		return compare("=", true), checked == (operator == Neq), err
	}
	if day, isDay := dayOf(value); isDay && known.Type == field.DateTime {
		return r.sameDay(operator, day), operator == Neq, nil
	}
	operand, err := r.operand(known, value)
	return compare(signs[operator], operand), operator == Neq, err
}

func (r *resolver) sameDay(operator Operator, day time.Time) test {
	next := day.AddDate(0, 0, 1)
	var from, until *time.Time
	switch operator {
	case Gt:
		from = &next
	case Gte:
		from = &day
	case Lt:
		until = &day
	case Lte:
		until = &next
	default:
		from, until = &day, &next
	}
	return r.calendar.days(field.DateTime, from, until)
}

func Relation(path string) (relation, name string, ok bool) {
	relation, name, ok = strings.Cut(path, ".")
	return relation, name, ok && relation != "" && name != ""
}
