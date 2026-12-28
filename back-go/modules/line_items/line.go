package line_items

import (
	"context"
	"errors"
	"slices"
	"strings"

	"aphel/clock"
	lines "aphel/contracts/line_items"
	"aphel/fault"
	"aphel/field"
	"aphel/native"
	"aphel/payload"

	"github.com/shopspring/decimal"
)

const (
	invalidItem   = "invalid line item"
	required      = "is required"
	moneyPlaces   = 2
	countedPlaces = 4

	moneyProblem    = "must be a non-negative number with at most 2 decimal places"
	quantityProblem = "must be a number greater than zero with at most 4 decimal places"
	taxProblem      = "must be between 0 and 100 with at most four decimals"

	codeCurrencyMismatch = "product_currency_mismatch"
)

var hundred = decimal.NewFromInt(100)

type Request struct {
	ProductID     payload.Optional[string]           `json:"product_id"`
	Name          payload.Optional[string]           `json:"name"`
	Unit          payload.Optional[string]           `json:"unit"`
	Quantity      payload.Optional[any]              `json:"quantity"`
	UnitPrice     payload.Optional[any]              `json:"unit_price"`
	DiscountKind  payload.Optional[lines.Discount]   `json:"discount_type"`
	DiscountValue payload.Optional[any]              `json:"discount_value"`
	TaxPercent    payload.Optional[any]              `json:"tax_percent"`
	Recurrence    payload.Optional[lines.Recurrence] `json:"recurrence"`
	TermMonths    payload.Optional[any]              `json:"term_months"`
}

func textOf(value *any) string {
	if value == nil {
		return ""
	}
	return lines.InputText(*value)
}

func number(text string, places int32) (decimal.Decimal, bool) {
	value, err := decimal.NewFromString(strings.TrimSpace(text))
	return value, err == nil && value.Equal(value.Truncate(places))
}

func wantedProducts(requests []Request) []string {
	var ids []string
	for index := range requests {
		if value := requests[index].ProductID.Value; value != nil {
			if id, valid := clock.ParseID(strings.TrimSpace(*value)); valid {
				ids = append(ids, id)
			}
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

func resolved(ctx context.Context, base *lines.Line, currency string, requests []Request) ([]lines.Line, error) {
	products, err := lines.CatalogItems(ctx, wantedProducts(requests))
	if err != nil {
		return nil, err
	}
	written := make([]lines.Line, len(requests))
	for index := range requests {
		if written[index], err = requests[index].resolve(base, currency, products); err != nil {
			return nil, err
		}
	}
	return written, nil
}

type resolution struct {
	*Request
	line     lines.Line
	problems fault.Problems
}

func (r *Request) resolve(base *lines.Line, currency string, products map[string]lines.CatalogItem) (lines.Line, error) {
	w := &resolution{Request: r, line: lines.Line{Quantity: decimal.NewFromInt(1), DiscountKind: lines.NoDiscount, Recurrence: lines.Once}}
	if base != nil {
		w.line = *base
	}
	if err := w.product(currency, products); err != nil {
		return w.line, err
	}
	w.texts()
	w.amounts()
	w.recurrence()
	if err := w.problems.Failure(invalidItem); err != nil {
		return w.line, err
	}
	_, err := total(&w.line)
	return w.line, err
}

func (w *resolution) product(currency string, products map[string]lines.CatalogItem) error {
	if !w.ProductID.Set {
		return nil
	}
	if w.ProductID.Value == nil || strings.TrimSpace(*w.ProductID.Value) == "" {
		w.line.ProductID = nil
		return nil
	}
	id, valid := clock.ParseID(strings.TrimSpace(*w.ProductID.Value))
	if valid && w.line.ProductID != nil && *w.line.ProductID == id {
		return nil
	}
	known, found := products[id]
	switch {
	case !valid:
		w.problems.Check("product_id", "must be a valid id")
	case !found:
		w.problems.Check("product_id", "product was not found")
	case !known.Active:
		w.problems.Check("product_id", "product is inactive")
	case known.Currency != currency:
		failure := fault.Field("the product is priced in another currency", "product_id", "product is priced in "+known.Currency+" but the record uses "+currency)
		failure.Code = codeCurrencyMismatch
		return failure
	default:
		w.line.ProductID = &id
		w.copy(&known)
	}
	return nil
}

func (w *resolution) copy(known *lines.CatalogItem) {
	if !w.Name.Set {
		w.line.Name = known.Name
	}
	if !w.Unit.Set {
		w.line.Unit = known.Unit
	}
	if !w.UnitPrice.Set {
		w.line.UnitPrice = known.Price
	}
	if !w.Recurrence.Set {
		w.line.Recurrence = known.Recurrence
	}
	if !w.TermMonths.Set {
		w.line.TermMonths = known.TermMonths
	}
}

func (w *resolution) text(key string, value *string, longest int) *string {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil
	}
	written, err := native.Text(longest)(strings.TrimSpace(*value))
	if err != nil {
		w.problems.Check(key, err.Error())
		return nil
	}
	return new(written.(string))
}

func (w *resolution) texts() {
	if w.Name.Set {
		w.line.Name = ""
		if name := w.text("name", w.Name.Value, lines.LongestName); name != nil {
			w.line.Name = *name
		}
	}
	if strings.TrimSpace(w.line.Name) == "" && !w.problems.On("name") {
		w.problems.Check("name", required)
	}
	if w.Unit.Set {
		w.line.Unit = w.text("unit", w.Unit.Value, lines.LongestUnit)
	}
}

func (w *resolution) money(key string, written payload.Optional[any], target *decimal.Decimal) {
	if !written.Set {
		return
	}
	text := textOf(written.Value)
	if text == "" {
		*target = decimal.Zero
		return
	}
	value, valid := number(text, moneyPlaces)
	if valid {
		value, valid = lines.NormalizeMoney(value)
	}
	if !valid {
		w.problems.Check(key, moneyProblem)
		return
	}
	*target = value
}

func (w *resolution) amounts() {
	if w.Quantity.Set {
		quantity, valid := number(textOf(w.Quantity.Value), countedPlaces)
		if valid {
			quantity, valid = lines.NormalizeQuantity(quantity)
		}
		if w.line.Quantity = quantity; !valid {
			w.problems.Check("quantity", quantityProblem)
		}
	}
	w.money("unit_price", w.UnitPrice, &w.line.UnitPrice)
	if w.DiscountKind.Set {
		if w.line.DiscountKind = lines.NoDiscount; w.DiscountKind.Value != nil {
			w.line.DiscountKind = *w.DiscountKind.Value
		}
	}
	w.money("discount_value", w.DiscountValue, &w.line.DiscountValue)
	if w.TaxPercent.Set {
		percent, err := decimal.NewFromString(textOf(w.TaxPercent.Value))
		if w.line.TaxPercent = percent; err != nil || percent.IsNegative() || percent.GreaterThan(hundred) || percent.Exponent() < -countedPlaces {
			w.problems.Check("tax_percent", taxProblem)
		}
	}
	if w.line.DiscountKind == lines.NoDiscount {
		w.line.DiscountValue = decimal.Zero
	}
}

func (w *resolution) recurrence() {
	if w.Recurrence.Set {
		if w.line.Recurrence = lines.Once; w.Recurrence.Value != nil {
			w.line.Recurrence = *w.Recurrence.Value
		}
	}
	if w.TermMonths.Set {
		w.line.TermMonths = nil
		if text := textOf(w.TermMonths.Value); text != "" {
			months, valid := lines.ParseTerm(text)
			if w.line.TermMonths = &months; !valid {
				w.problems.Check("term_months", lines.TermProblem)
			}
		}
	}
	if w.line.Recurrence == lines.Once {
		w.line.TermMonths = nil
	}
}

func total(line *lines.Line) (decimal.Decimal, error) {
	amounts, err := line.Amounts()
	switch {
	case errors.Is(err, lines.ErrPercentOutOfRange):
		return amounts.Total, fault.Field(invalidItem, "discount_value", "must be a percentage between 0 and 100")
	case errors.Is(err, lines.ErrTaxOutOfRange):
		return amounts.Total, fault.Field(invalidItem, "tax_percent", "must be between 0 and 100")
	case err != nil:
		return amounts.Total, fault.Field(invalidItem, "unit_price", "the line total is too large")
	}
	return amounts.Total, nil
}

func snapshot(item *lines.Item) map[string]any {
	line := &item.Line
	return map[string]any{
		"product_id": line.ProductID, "name": line.Name, "unit": line.Unit,
		"quantity": field.DecimalJSON(line.Quantity), "unit_price": field.DecimalJSON(line.UnitPrice),
		"discount_type": line.DiscountKind, "discount_value": field.DecimalJSON(line.DiscountValue),
		"recurrence": line.Recurrence, "term_months": line.TermMonths,
		"tax_percent": field.DecimalJSON(line.TaxPercent), "total": field.DecimalJSON(item.Total),
	}
}

func requestOf(line *lines.Line, keepsProduct bool) Request {
	given := func(value any) payload.Optional[any] { return payload.Optional[any]{Set: true, Value: &value} }
	request := Request{
		ProductID: payload.Optional[string]{Set: true}, Name: payload.Optional[string]{Set: true, Value: &line.Name}, Unit: payload.Optional[string]{Set: true, Value: line.Unit},
		Quantity: given(line.Quantity.String()), UnitPrice: given(lines.Money(line.UnitPrice)),
		DiscountKind: payload.Optional[lines.Discount]{Set: true, Value: &line.DiscountKind}, DiscountValue: given(lines.Money(line.DiscountValue)),
		TaxPercent: given(line.TaxPercent.String()), Recurrence: payload.Optional[lines.Recurrence]{Set: true, Value: &line.Recurrence},
		TermMonths: payload.Optional[any]{Set: true},
	}
	if keepsProduct {
		request.ProductID.Value = line.ProductID
	}
	if line.TermMonths != nil {
		request.TermMonths = given(int64(*line.TermMonths))
	}
	return request
}
