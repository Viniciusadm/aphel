package quotes

import (
	"errors"
	"fmt"

	lines "aphel/contracts/line_items"
	"aphel/fault"

	"github.com/shopspring/decimal"
)

const percentProblem = "must be a percentage between 0 and 100"

var (
	hundred    = decimal.NewFromInt(100)
	moneyLimit = decimal.New(1, 16)
)

type totals struct {
	itemsDiscount decimal.Decimal
	netSubtotal   decimal.Decimal
	discount      decimal.Decimal
}

func validPercent(value decimal.Decimal) bool {
	return !value.IsNegative() && !value.GreaterThan(hundred)
}

func path(index int, name string) string { return fmt.Sprintf("items.%d.%s", index, name) }

func (i *item) price(index int) error {
	if !validPercent(i.TaxPercent) {
		return fault.Field(invalid, path(index, "tax_percent"), percentProblem)
	}
	line := lines.Line{Quantity: i.Quantity, UnitPrice: i.UnitPrice, DiscountKind: i.DiscountKind, DiscountValue: i.DiscountValue}
	amounts, err := line.Amounts()
	if errors.Is(err, lines.ErrPercentOutOfRange) {
		return fault.Field(invalid, path(index, "discount_value"), percentProblem)
	}
	if err != nil {
		return fault.Field(invalid, path(index, "unit_price"), "the line total is too large")
	}
	i.Gross, i.Discount = amounts.Gross, amounts.Discount
	return nil
}

func share(rows []item, total, base decimal.Decimal) {
	last := -1
	for index := range rows {
		if rows[index].Share = decimal.Zero; rows[index].Gross.GreaterThan(rows[index].Discount) {
			last = index
		}
	}
	if last < 0 || !total.IsPositive() || !base.IsPositive() {
		return
	}
	given := decimal.Zero
	for index := range rows[:last] {
		net := rows[index].Gross.Sub(rows[index].Discount)
		rows[index].Share = decimal.Min(lines.Round(total.Mul(net).Div(base)), net)
		given = given.Add(rows[index].Share)
	}
	net := rows[last].Gross.Sub(rows[last].Discount)
	rows[last].Share = decimal.Min(decimal.Max(total.Sub(given), decimal.Zero), net)
}

func (q *quote) add(rows []item) (found totals, err error) {
	subtotal := decimal.Zero
	for index := range rows {
		if err := rows[index].price(index); err != nil {
			return found, err
		}
		subtotal, found.itemsDiscount = subtotal.Add(rows[index].Gross), found.itemsDiscount.Add(rows[index].Discount)
	}
	found.netSubtotal = subtotal.Sub(found.itemsDiscount)
	discount, valid := lines.LineDiscount(found.netSubtotal, q.DiscountKind, q.DiscountValue)
	if !valid {
		return found, fault.Field(invalid, "discount_value", percentProblem)
	}
	found.discount = discount
	share(rows, discount, found.netSubtotal)
	tax, total := decimal.Zero, decimal.Zero
	for index := range rows {
		row := &rows[index]
		taxable := row.Gross.Sub(row.Discount).Sub(row.Share)
		row.Tax = lines.Round(taxable.Mul(row.TaxPercent).Div(hundred))
		row.Total = taxable.Add(row.Tax)
		tax, total = tax.Add(row.Tax), total.Add(row.Total)
	}
	if !subtotal.LessThan(moneyLimit) || !total.LessThan(moneyLimit) {
		return found, fault.Field(invalid, "items", "the quote total is too large")
	}
	q.Subtotal, q.DiscountTotal, q.TaxTotal, q.Total = subtotal, found.itemsDiscount.Add(discount), tax, total
	return found, nil
}

func portion(part, whole decimal.Decimal) decimal.Decimal {
	if !whole.IsPositive() {
		return decimal.Zero
	}
	return part.Mul(hundred).Div(whole)
}

func (t *totals) largest(rows []item) decimal.Decimal {
	most := decimal.Max(portion(t.discount, t.netSubtotal), decimal.Zero)
	for index := range rows {
		most = decimal.Max(most, portion(rows[index].Discount, rows[index].Gross))
	}
	return most
}

func (t *totals) exceed(rows []item, limit *decimal.Decimal) bool {
	return limit != nil && t.largest(rows).GreaterThan(*limit)
}
