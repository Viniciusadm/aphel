package lines

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"aphel/payload"

	"github.com/shopspring/decimal"
)

const (
	LongestTerm    = 600
	LongestUnit    = 32
	LongestName    = 255
	MostLines      = 200
	TermProblem    = "must be a whole number of months between 1 and 600"
	moneyDecimals  = 2
	quantityPlaces = 4
	moneyDigits    = 16
	quantityDigits = 12
)

var (
	hundred       = decimal.NewFromInt(100)
	moneyLimit    = decimal.New(1, moneyDigits)
	quantityLimit = decimal.New(1, quantityDigits)

	ErrPercentOutOfRange = errors.New("the discount percentage is out of range")
	ErrTaxOutOfRange     = errors.New("the tax percentage is out of range")
	ErrTooLarge          = errors.New("the line total is too large")
)

type Recurrence string

const (
	Once      Recurrence = "none"
	Monthly   Recurrence = "monthly"
	Quarterly Recurrence = "quarterly"
	Yearly    Recurrence = "yearly"
)

func (Recurrence) Choices() []string { return []string{"none", "monthly", "quarterly", "yearly"} }

func (r Recurrence) Known() bool { return slices.Contains(r.Choices(), string(r)) }

func (r Recurrence) Months() int64 {
	return map[Recurrence]int64{Monthly: 1, Quarterly: 3, Yearly: 12}[r]
}

type Discount string

const (
	NoDiscount Discount = "none"
	Percent    Discount = "percent"
	Fixed      Discount = "amount"
)

func (Discount) Choices() []string { return []string{"none", "percent", "amount"} }

type AmountMode string

const (
	Manual    AmountMode = "manual"
	FromItems AmountMode = "items"
)

func (AmountMode) Choices() []string { return []string{"manual", "items"} }

func ParseTerm(written string) (months int, ok bool) {
	number, err := strconv.ParseFloat(strings.TrimSpace(written), 64)
	if err != nil || number != float64(int(number)) || number < 1 || number > LongestTerm {
		return 0, false
	}
	return int(number), true
}

func Money(value decimal.Decimal) string {
	return value.RoundBank(moneyDecimals).StringFixed(moneyDecimals)
}

func Round(value decimal.Decimal) decimal.Decimal { return value.Round(moneyDecimals) }

func NormalizeMoney(value decimal.Decimal) (decimal.Decimal, bool) {
	amount := Round(value)
	return amount, !amount.IsNegative() && amount.LessThan(moneyLimit)
}

func InputText(value any) string {
	if text, ok := value.(string); ok || value == nil {
		return strings.TrimSpace(text)
	}
	encoded, _ := payload.Encode(value)
	return string(encoded)
}

func ParseMoney(written string) (decimal.Decimal, bool) {
	value, err := decimal.NewFromString(strings.TrimSpace(written))
	if err != nil {
		return value, false
	}
	return NormalizeMoney(value)
}

func NormalizeQuantity(value decimal.Decimal) (decimal.Decimal, bool) {
	quantity := value.Round(quantityPlaces)
	return quantity, quantity.IsPositive() && quantity.LessThan(quantityLimit)
}

func LineDiscount(gross decimal.Decimal, kind Discount, value decimal.Decimal) (decimal.Decimal, bool) {
	if gross.IsNegative() || value.IsNegative() || kind == Percent && value.GreaterThan(hundred) {
		return decimal.Zero, false
	}
	switch kind {
	case Percent:
		return decimal.Min(Round(gross.Mul(value).Div(hundred)), gross), true
	case Fixed:
		return decimal.Min(value, gross), true
	}
	return decimal.Zero, true
}

type Line struct {
	ProductID     *string         `json:"product_id"`
	Name          string          `json:"name"`
	Unit          *string         `json:"unit"`
	Quantity      decimal.Decimal `json:"quantity"`
	UnitPrice     decimal.Decimal `json:"unit_price"`
	DiscountKind  Discount        `json:"discount_kind"`
	DiscountValue decimal.Decimal `json:"discount_value"`
	TaxPercent    decimal.Decimal `json:"tax_percent"`
	Recurrence    Recurrence      `json:"recurrence"`
	TermMonths    *int            `json:"term_months"`
}

type Amounts struct {
	Gross, Discount, Net, Tax, Total decimal.Decimal
}

func (l *Line) Amounts() (found Amounts, err error) {
	found.Gross = Round(l.Quantity.Mul(l.UnitPrice))
	if !found.Gross.LessThan(moneyLimit) || !l.Quantity.IsPositive() || l.UnitPrice.IsNegative() || l.DiscountValue.IsNegative() {
		return found, ErrTooLarge
	}
	discount, valid := LineDiscount(found.Gross, l.DiscountKind, l.DiscountValue)
	if !valid {
		return found, ErrPercentOutOfRange
	}
	if l.TaxPercent.IsNegative() || l.TaxPercent.GreaterThan(hundred) {
		return found, ErrTaxOutOfRange
	}
	found.Discount, found.Net = discount, found.Gross.Sub(discount)
	found.Tax = Round(found.Net.Mul(l.TaxPercent).Div(hundred))
	found.Total = found.Net.Add(found.Tax)
	if !found.Total.LessThan(moneyLimit) {
		return found, ErrTooLarge
	}
	return found, nil
}
