package field

import (
	"strconv"
	"strings"

	"github.com/shopspring/decimal"
)

const longestDecimal = 60

func parseDecimal(text string) (decimal.Decimal, bool) {
	if len(text) > longestDecimal || strings.TrimLeft(text, "+-.0123456789eE_") != "" {
		return decimal.Decimal{}, false
	}
	number, err := decimal.NewFromString(text)
	if err != nil || number.Exponent() > longestDecimal || number.Exponent() < -longestDecimal {
		return decimal.Decimal{}, false
	}
	return number, true
}

func decimalOf(value any) (decimal.Decimal, bool) {
	switch value := value.(type) {
	case int64:
		return decimal.NewFromInt(value), true
	case uint64:
		return parseDecimal(strconv.FormatUint(value, 10))
	case float64:
		return parseDecimal(strconv.FormatFloat(value, 'g', -1, 64))
	case string:
		return parseDecimal(strings.TrimSpace(value))
	}
	return decimal.Decimal{}, false
}

func DecimalJSON(number decimal.Decimal) any {
	if number.IsInteger() && number.BigInt().IsInt64() {
		return number.IntPart()
	}
	return number.InexactFloat64()
}
