package query

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/clock"
	"aphel/field"
	"aphel/fields"
)

const (
	CurrentUser    = "me"
	longestOperand = 1024
	badMoment      = "must be a date (YYYY-MM-DD) or an RFC 3339 date and time"
)

func nonEmpty(value any) (string, error) {
	written, _ := value.(string)
	written = strings.TrimSpace(written)
	if written == "" || utf8.RuneCountInString(written) > longestOperand {
		return "", field.Problem("must be a non-empty string")
	}
	return written, nil
}

func dayOf(value any) (time.Time, bool) {
	written, _ := value.(string)
	day, err := time.Parse(field.DayLayout, strings.TrimSpace(written))
	return day, err == nil
}

func daysOf(value any) (int, error) {
	days, ok := value.(int64)
	if written, isText := value.(string); isText {
		parsed, err := strconv.ParseInt(strings.TrimSpace(written), 10, 64)
		days, ok = parsed, err == nil
	}
	if !ok || days < 0 || days > mostDays {
		return 0, field.Problem(fmt.Sprintf("must be an integer between 0 and %d", mostDays))
	}
	return int(days), nil
}

func flagOf(value any) (bool, error) {
	if written, ok := value.(string); ok {
		value = map[string]any{"true": true, "false": false}[strings.TrimSpace(written)]
	}
	flag, ok := value.(bool)
	if !ok {
		return false, field.Problem("must be true or false")
	}
	return flag, nil
}

func listOf(value any, wrong string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, field.Problem(wrong)
	}
	if len(items) == 0 || len(items) > mostValues {
		return nil, field.Problem(fmt.Sprintf("must have between 1 and %d values", mostValues))
	}
	return items, nil
}

func idsOf(value any) ([]any, error) {
	items, err := listOf(value, "must be a list of ids")
	if err != nil {
		return nil, err
	}
	ids, seen := make([]any, 0, len(items)), map[string]bool{}
	for _, item := range items {
		id, problem := singleID(item)
		if problem != "" {
			return nil, field.Problem(problem)
		}
		if !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	return ids, nil
}

func (r *resolver) operand(known *fields.Resolved, value any) (any, error) {
	switch known.Type {
	case field.Number, field.Currency:
		return field.ParseNumber(value)
	case field.Checkbox:
		return flagOf(value)
	case field.Date:
		if day, ok := dayOf(value); ok {
			return day, nil
		}
		return nil, field.Problem("must be a date in the format YYYY-MM-DD")
	case field.DateTime:
		written, _ := value.(string)
		moment, err := time.Parse(time.RFC3339Nano, strings.ToUpper(strings.TrimSpace(written)))
		if err != nil {
			return nil, field.Problem(badMoment)
		}
		return moment.UTC(), nil
	}
	written, err := nonEmpty(value)
	if err != nil {
		return nil, err
	}
	switch known.Type {
	case field.Phone:
		if normalized, err := field.NormalizePhone(written, known.Config.PhoneCountry()); err == nil {
			return normalized, nil
		}
	case field.Select, field.MultiSelect:
		return choice(known, written)
	case field.User, field.Team, field.Record, field.References, field.File, field.Image:
		if known.Type == field.User && written == CurrentUser {
			return r.scope.UserID, nil
		}
		if id, ok := clock.ParseID(written); ok {
			return id, nil
		}
		return nil, field.Problem("must be a valid id")
	}
	return written, nil
}

func choice(known *fields.Resolved, written string) (any, error) {
	option := known.OptionWith(written)
	switch {
	case option != nil && known.Custom():
		return option.ID, nil
	case option != nil, !known.Custom() && len(known.Options) == 0:
		return written, nil
	}
	return nil, field.Problem(fmt.Sprintf("option %q does not exist", written))
}

func trimmed(written string) string { return strings.TrimSpace(written) }
