package formula

import (
	"cmp"
	"math/big"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/field"
	"aphel/text"

	"github.com/shopspring/decimal"
)

const (
	mostRoundDecimals = 6
	furthestDay       = 3_650_000
)

var (
	tooLarge    = decimal.New(1, 18)
	largestUnit = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 96), big.NewInt(1))
)

func fit(number decimal.Decimal) decimal.Decimal {
	if number.Exponent() < -most {
		number = number.RoundBank(most)
	}
	for number.Exponent() < 0 && number.Coefficient().CmpAbs(largestUnit) > 0 {
		number = number.RoundBank(-number.Exponent() - 1)
	}
	return number
}

func KindOf(value any) Kind {
	switch value.(type) {
	case decimal.Decimal:
		return Number
	case string:
		return Text
	case time.Time:
		return Date
	case bool:
		return Boolean
	}
	return Null
}

func Empty(value any) bool {
	written, isText := value.(string)
	return value == nil || isText && strings.TrimSpace(written) == ""
}

func AsText(value any) string {
	switch value := value.(type) {
	case decimal.Decimal:
		return value.String()
	case string:
		return value
	case time.Time:
		return value.Format(field.DayLayout)
	case bool:
		if value {
			return "true"
		}
		return "false"
	}
	return ""
}

type Values struct {
	Fields     map[string]any
	Aggregates map[Aggregate]any
	Today      time.Time
}

func (e *Expression) Evaluate(with *Values) any {
	switch e.operation {
	case literal:
		return e.value
	case fieldValue:
		return with.Fields[e.name]
	case negate:
		if number, ok := e.operands[0].Evaluate(with).(decimal.Decimal); ok {
			return number.Neg()
		}
	case not:
		if value, ok := e.operands[0].Evaluate(with).(bool); ok {
			return !value
		}
	case binary:
		return e.combined(with)
	case call:
		return e.called(with)
	}
	return nil
}

func bounded(number decimal.Decimal) any {
	number = fit(number)
	if number.Abs().LessThan(tooLarge) {
		return number
	}
	return nil
}

func shift(day time.Time, days decimal.Decimal) any {
	days = days.Truncate(0)
	if days.Abs().GreaterThan(decimal.NewFromInt(furthestDay)) {
		return nil
	}
	return day.AddDate(0, 0, int(days.IntPart()))
}

func between(from, to time.Time) decimal.Decimal {
	return decimal.NewFromInt(int64(to.Sub(from) / (24 * time.Hour)))
}

func compare(left, right any) (order int, comparable bool) {
	switch left := left.(type) {
	case decimal.Decimal:
		if right, ok := right.(decimal.Decimal); ok {
			return left.Cmp(right), true
		}
	case string:
		if right, ok := right.(string); ok {
			return cmp.Compare(strings.ToLower(left), strings.ToLower(right)), true
		}
	case time.Time:
		if right, ok := right.(time.Time); ok {
			return left.Compare(right), true
		}
	case bool:
		if right, ok := right.(bool); ok {
			return cmp.Compare(rank(left), rank(right)), true
		}
	}
	return 0, false
}

func rank(value bool) int {
	if value {
		return 1
	}
	return 0
}

func (e *Expression) combined(with *Values) any {
	left := e.operands[0].Evaluate(with)
	if e.name == "and" || e.name == "or" {
		if (left == true) == (e.name == "or") {
			return left == true
		}
		return e.operands[1].Evaluate(with) == true
	}
	right := e.operands[1].Evaluate(with)
	switch e.name {
	case "=", "!=":
		equal := Empty(left) && Empty(right)
		if !Empty(left) && !Empty(right) {
			order, comparable := compare(left, right)
			equal = comparable && order == 0
		}
		return equal == (e.name == "=")
	case "<", "<=", ">", ">=":
		order, comparable := compare(left, right)
		if !comparable {
			return nil
		}
		return map[string]bool{"<": order < 0, "<=": order <= 0, ">": order > 0, ">=": order >= 0}[e.name]
	}
	return arithmetic(e.name, left, right)
}

func arithmetic(operator string, left, right any) any {
	leftNumber, numberLeft := left.(decimal.Decimal)
	rightNumber, numberRight := right.(decimal.Decimal)
	leftDay, dayLeft := left.(time.Time)
	rightDay, dayRight := right.(time.Time)
	switch {
	case numberLeft && numberRight:
		return calculate(operator, leftNumber, rightNumber)
	case operator == "+" && dayLeft && numberRight:
		return shift(leftDay, rightNumber)
	case operator == "+" && numberLeft && dayRight:
		return shift(rightDay, leftNumber)
	case operator == "-" && dayLeft && dayRight:
		return between(rightDay, leftDay)
	case operator == "-" && dayLeft && numberRight:
		return shift(leftDay, rightNumber.Neg())
	}
	return nil
}

func calculate(operator string, left, right decimal.Decimal) any {
	switch operator {
	case "+":
		return bounded(left.Add(right))
	case "-":
		return bounded(left.Sub(right))
	case "*":
		return bounded(left.Mul(right))
	}
	if right.IsZero() {
		return nil
	}
	return bounded(left.DivRound(right, most+2))
}

func (e *Expression) called(with *Values) any {
	if isAggregate(e.name, len(e.operands)) {
		aggregate := aggregateOf(e)
		if value, found := with.Aggregates[aggregate]; found {
			return value
		}
		return aggregate.Default()
	}
	switch e.name {
	case "today":
		return with.Today
	case "if":
		if e.operands[0].Evaluate(with) == true {
			return e.operands[1].Evaluate(with)
		}
		return e.operands[2].Evaluate(with)
	case "coalesce":
		for _, argument := range e.operands {
			if value := argument.Evaluate(with); !Empty(value) {
				return value
			}
		}
		return nil
	case "concat":
		return e.joined(with)
	case "min", "max":
		return e.extreme(with)
	}
	values := make([]any, len(e.operands))
	for index, argument := range e.operands {
		values[index] = argument.Evaluate(with)
	}
	return apply(e.name, values, with.Today)
}

func (e *Expression) joined(with *Values) any {
	var written strings.Builder
	for _, argument := range e.operands {
		written.WriteString(AsText(argument.Evaluate(with)))
		if written.Len() > longestTextValue*utf8.UTFMax {
			break
		}
	}
	return text.Cut(written.String(), longestTextValue)
}

func (e *Expression) extreme(with *Values) (best any) {
	wanted := 1
	if e.name == "min" {
		wanted = -1
	}
	for _, argument := range e.operands {
		value := argument.Evaluate(with)
		if value == nil {
			continue
		}
		if order, _ := compare(value, best); best == nil || order == wanted {
			best = value
		}
	}
	return best
}

func apply(name string, values []any, today time.Time) any {
	if name == "is_empty" {
		return Empty(values[0])
	}
	switch first := values[0].(type) {
	case string:
		switch name {
		case "upper":
			return strings.ToUpper(first)
		case "lower":
			return strings.ToLower(first)
		case "len":
			return decimal.NewFromInt(int64(utf8.RuneCountInString(first)))
		}
	case time.Time:
		return applyToDay(name, first, values[1:], today)
	case decimal.Decimal:
		return applyToNumber(name, first, values[1:])
	}
	return nil
}

func applyToDay(name string, day time.Time, others []any, today time.Time) any {
	switch name {
	case "days_until":
		return between(today, day)
	case "days_since":
		return between(day, today)
	case "days_between":
		if end, ok := others[0].(time.Time); ok {
			return between(day, end)
		}
	case "add_days":
		if days, ok := others[0].(decimal.Decimal); ok {
			return shift(day, days)
		}
	}
	return nil
}

func applyToNumber(name string, number decimal.Decimal, others []any) any {
	switch name {
	case "abs":
		return number.Abs()
	case "floor":
		return number.Floor()
	case "ceil":
		return number.Ceil()
	case "round":
		if len(others) == 0 {
			return number.Round(0)
		}
		decimals, ok := others[0].(decimal.Decimal)
		if !ok || decimals.Truncate(0).IsNegative() {
			return nil
		}
		return number.Round(int32(decimal.Min(decimals.Truncate(0), decimal.NewFromInt(mostRoundDecimals)).IntPart()))
	}
	return nil
}
