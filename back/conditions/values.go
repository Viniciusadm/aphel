package conditions

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"aphel/field"
	"aphel/period"
	"aphel/text"
)

const shortestPhone = 8

func samePhone(left, right string) bool {
	if len(left) > len(right) {
		left, right = right, left
	}
	return left == right || len(left) >= shortestPhone && strings.HasSuffix(right, left)
}

func numeral(value any) (string, bool) {
	switch value := value.(type) {
	case int:
		return strconv.Itoa(value), true
	case int64:
		return strconv.FormatInt(value, 10), true
	case uint64:
		return strconv.FormatUint(value, 10), true
	case float64:
		shown := strconv.FormatFloat(value, 'f', -1, 64)
		if value == math.Trunc(value) {
			shown += ".0"
		}
		return shown, true
	}
	return "", false
}

func digits(value any) string {
	if shown, ok := numeral(value); ok {
		return shown
	}
	shown, _ := value.(string)
	return strings.Map(func(letter rune) rune {
		if letter < '0' || letter > '9' {
			return -1
		}
		return letter
	}, shown)
}

func folded(value any) (string, bool) {
	switch value := value.(type) {
	case string:
		return text.Plain(strings.TrimSpace(value)), true
	case bool:
		return strconv.FormatBool(value), true
	}
	return numeral(value)
}

func written(kind field.Type, value, operand any, test func(text, needle string) bool) bool {
	comparable := func(value any) string {
		if kind == field.Phone {
			return digits(value)
		}
		shown, _ := folded(value)
		return shown
	}
	needle := comparable(operand)
	if needle == "" {
		return false
	}
	if items, several := value.([]any); several {
		return slices.ContainsFunc(items, func(item any) bool { return test(comparable(item), needle) })
	}
	return test(comparable(value), needle)
}

func whole(value any) (int, bool) {
	switch value := value.(type) {
	case int:
		return value, true
	case int64:
		return int(value), true
	}
	return 0, false
}

func number(value any) (float64, bool) {
	shown, ok := numeral(value)
	if !ok {
		shown, _ = value.(string)
	}
	parsed, err := strconv.ParseFloat(strings.TrimSpace(shown), 64)
	return parsed, err == nil && !math.IsInf(parsed, 0) && !math.IsNaN(parsed)
}

func parsed(layout string, value any) (time.Time, bool) {
	shown, _ := value.(string)
	moment, err := time.Parse(layout, strings.TrimSpace(shown))
	return moment, err == nil
}

func date(value any) (time.Time, bool) { return parsed(field.DayLayout, value) }

func instant(value any) (time.Time, bool) { return parsed(time.RFC3339, value) }

func (c *Context) localDay(kind field.Type, value any) (time.Time, bool) {
	if kind == field.DateTime {
		if moment, ok := instant(value); ok {
			return period.LocalDay(moment, c.Zone), true
		}
	} else if kind != field.Date {
		return time.Time{}, false
	}
	return date(value)
}

func (c *Context) compare(kind field.Type, value, operand any) (order int, known bool) {
	switch kind {
	case field.Number, field.Currency:
		left, leftKnown := number(value)
		right, rightKnown := number(operand)
		return cmp.Compare(left, right), leftKnown && rightKnown
	case field.Date, field.DateTime:
		if day, ok := date(operand); ok {
			own, known := c.localDay(kind, value)
			return own.Compare(day), known
		}
		if kind == field.Date {
			return 0, false
		}
		left, leftKnown := instant(value)
		right, rightKnown := instant(operand)
		return left.Compare(right), leftKnown && rightKnown
	}
	return 0, false
}
