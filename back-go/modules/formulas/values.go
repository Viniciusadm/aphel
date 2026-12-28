package formulas

import (
	"strconv"
	"strings"
	"time"

	"aphel/field"
	"aphel/formula"
	"aphel/period"
	"aphel/text"

	"github.com/shopspring/decimal"
)

const (
	longestText  = 1024
	storedMoment = "2006-01-02 15:04:05"
)

var tooLarge = decimal.New(1, 18)

func localDay(moment time.Time, zone *time.Location) time.Time { return period.LocalDay(moment, zone) }

func dayOf(written string) any {
	day, err := time.Parse(field.DayLayout, written)
	if err != nil {
		return nil
	}
	return day
}

func optionLabel(known *field.Definition, written string) any {
	if option := known.OptionWith(written); option != nil {
		return option.Label
	}
	return written
}

func fromColumn(known *field.Definition, written string, zone *time.Location) any {
	switch kindOf(known.Type) {
	case formula.Number:
		if number, err := decimal.NewFromString(written); err == nil {
			return number
		}
	case formula.Date:
		if known.Type == field.Date {
			return dayOf(written)
		}
		if moment, err := time.Parse(storedMoment, written); err == nil {
			return localDay(moment, zone)
		}
	case formula.Boolean:
		return written != "0"
	case formula.Text:
		if known.Type == field.Select {
			return optionLabel(known, written)
		}
		return written
	}
	return nil
}

func fromStored(known *field.Definition, value any, zone *time.Location) any {
	switch value := value.(type) {
	case decimal.Decimal, bool:
		return value
	case time.Time:
		return localDay(value, zone)
	case string:
		switch known.Type {
		case field.Date:
			return dayOf(value)
		case field.Select:
			if option := known.OptionByID(value); option != nil {
				return option.Label
			}
			return nil
		}
		if kindOf(known.Type) == formula.Text {
			return value
		}
	}
	return nil
}

func fromProposed(known *field.Definition, value any, zone *time.Location) any {
	switch kindOf(known.Type) {
	case formula.Number:
		if number, err := field.ParseNumber(value); err == nil {
			return number
		}
	case formula.Date:
		return proposedDay(value, zone)
	case formula.Boolean:
		if flag, ok := value.(bool); ok {
			return flag
		}
	case formula.Text:
		written, isText := value.(string)
		switch {
		case isText && known.Type == field.Select:
			return optionLabel(known, written)
		case isText:
			return written
		case known.Type != field.Select:
			return scalarText(value)
		}
	}
	return nil
}

func proposedDay(value any, zone *time.Location) any {
	switch value := value.(type) {
	case time.Time:
		return localDay(value, zone)
	case string:
		written := strings.TrimSpace(value)
		if moment, err := time.Parse(time.RFC3339, written); err == nil {
			return localDay(moment, zone)
		}
		if len(written) >= len(field.DayLayout) {
			return dayOf(written[:len(field.DayLayout)])
		}
	}
	return nil
}

func scalarText(value any) any {
	switch value := value.(type) {
	case bool:
		return strconv.FormatBool(value)
	case int64:
		return strconv.FormatInt(value, 10)
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64)
	case decimal.Decimal:
		return value.String()
	}
	return nil
}

func resultOf(known *field.Definition, value any) any {
	switch value := value.(type) {
	case decimal.Decimal:
		if known.Type != field.Number && known.Type != field.Currency {
			break
		}
		rounded := value.RoundBank(int32(known.Config.AllowedDecimals(known.Type)))
		if rounded.Abs().LessThan(tooLarge) {
			return rounded
		}
		return nil
	case time.Time:
		if known.Type == field.Date {
			return value
		}
	case bool:
		if known.Type == field.Checkbox {
			return value
		}
	}
	if known.Type != field.Text || formula.Empty(value) {
		return nil
	}
	return filled(text.Cut(strings.TrimSpace(formula.AsText(value)), longestText))
}

func filled(written string) any {
	if written == "" {
		return nil
	}
	return written
}

func storable(value any) any {
	if day, ok := value.(time.Time); ok {
		return day.Format(field.DayLayout)
	}
	return value
}

func same(stored, computed any) bool {
	left, leftNumber := stored.(decimal.Decimal)
	right, rightNumber := computed.(decimal.Decimal)
	if leftNumber && rightNumber {
		return left.Equal(right)
	}
	return !leftNumber && !rightNumber && stored == computed
}
