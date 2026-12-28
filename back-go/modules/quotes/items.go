package quotes

import (
	"context"
	"fmt"
	"strings"

	"aphel/clock"
	lines "aphel/contracts/line_items"
	"aphel/contracts/pricing"
	"aphel/fault"
	"aphel/module"

	"github.com/shopspring/decimal"
)

const longestDescription = 2_000

type offer struct {
	currency string
	listID   *string
	on       clock.Day
	reprice  bool
	catalog  map[string]lines.CatalogItem
	problems *fault.Problems
}

type pricedLine struct {
	*offer
	*item
	index   int
	written *itemRequest
	product *lines.CatalogItem
}

func (p *pricedLine) refuse(name, message string) { p.problems.Check(path(p.index, name), message) }

func countItems(count int) error {
	if count > lines.MostLines {
		return fault.Newf(fault.Validation, "quote_items_limit_reached", "a quote has at most %d items", lines.MostLines)
	}
	return nil
}

func (o *offer) resolve(ctx context.Context, written []itemRequest) ([]item, error) {
	if err := countItems(len(written)); err != nil {
		return nil, err
	}
	ids := []string{}
	for index := range written {
		if id, valid := clock.ParseID(chosen(written[index].ProductID)); valid {
			ids = append(ids, id)
		}
	}
	catalog, err := lines.CatalogItems(ctx, ids)
	if err != nil {
		return nil, err
	}
	o.catalog = catalog
	found := make([]item, len(written))
	for index := range written {
		found[index] = item{Quantity: decimal.NewFromInt(1), DiscountKind: lines.NoDiscount, Recurrence: lines.Once, Components: []component{}}
		line := &pricedLine{offer: o, item: &found[index], index: index, written: &written[index]}
		if err := line.fill(ctx); err != nil {
			return nil, err
		}
	}
	return found, nil
}

func (p *pricedLine) fill(ctx context.Context) error {
	refused := p.find()
	p.count()
	if err := p.charge(ctx); err != nil {
		return err
	}
	p.describe(refused)
	p.reduce()
	p.repeat()
	return nil
}

func (p *pricedLine) find() (refused bool) {
	written := chosen(p.written.ProductID)
	if written == "" {
		return false
	}
	id, valid := clock.ParseID(written)
	if !valid {
		p.refuse("product_id", mustBeID)
		return true
	}
	found, known := p.catalog[id]
	switch {
	case !known:
		p.refuse("product_id", "product was not found")
	case !found.Active:
		p.refuse("product_id", "product is inactive")
	default:
		p.product, p.ProductID = &found, &found.ID
		p.Name, p.Unit, p.Recurrence, p.TermMonths = found.Name, found.Unit, found.Recurrence, found.TermMonths
	}
	return p.product == nil
}

func (p *pricedLine) count() {
	written := lines.InputText(p.written.Quantity)
	if written == "" {
		return
	}
	number, err := decimal.NewFromString(written)
	quantity, valid := lines.NormalizeQuantity(number)
	if err != nil || !valid {
		p.refuse("quantity", "must be a number greater than zero with at most 4 decimal places")
		return
	}
	p.Quantity = quantity
}

func (p *pricedLine) charge(ctx context.Context) error {
	written := lines.InputText(p.written.UnitPrice)
	explicit := written != "" && !(p.reprice && p.product != nil)
	if explicit {
		price, valid := lines.ParseMoney(written)
		if !valid {
			p.refuse("unit_price", mustBeMoney)
		} else {
			p.UnitPrice = price
		}
	}
	if p.product == nil {
		return nil
	}
	expansion, err := expand(ctx, p.product.ID, p.listID)
	if err != nil {
		return err
	}
	if expansion != nil {
		for _, part := range expansion.Components {
			p.Components = append(p.Components, component{&part.ProductID, part.Name, part.Code, part.Quantity.String(), part.UnitPrice.StringFixed(2)})
		}
		if !explicit {
			p.take(expansion.Currency, expansion.UnitPrice)
		}
		return nil
	}
	if explicit {
		return nil
	}
	return p.list(ctx)
}

func (p *pricedLine) take(currency string, price decimal.Decimal) {
	if currency != p.currency {
		p.refuse("product_id", fmt.Sprintf("product is priced in %s but the quote uses %s", currency, p.currency))
		return
	}
	p.UnitPrice = price
}

func (p *pricedLine) list(ctx context.Context) error {
	if p.listID != nil {
		provider, found, err := module.Provider[pricing.Lists](ctx)
		if err != nil {
			return err
		}
		if found {
			resolved, err := provider.Price(ctx, pricing.Request{ListID: *p.listID, ProductID: p.product.ID, Quantity: p.Quantity, On: p.on.Time})
			if err != nil {
				return err
			}
			if resolved != nil && resolved.Currency == p.currency {
				p.UnitPrice = resolved.UnitPrice
				return nil
			}
		}
	}
	p.take(p.product.Currency, p.product.Price)
	return nil
}

func (p *pricedLine) describe(refused bool) {
	if chosen(p.written.Name) != "" {
		p.Name = ""
		if name := bounded(p.problems, path(p.index, "name"), p.written.Name, lines.LongestName); name != nil {
			p.Name = *name
		}
	}
	if strings.TrimSpace(p.Name) == "" && !refused {
		p.refuse("name", "is required")
	}
	p.Description = bounded(p.problems, path(p.index, "description"), p.written.Description, longestDescription)
	if p.written.Unit != nil {
		p.Unit = bounded(p.problems, path(p.index, "unit"), p.written.Unit, lines.LongestUnit)
	}
}

func (p *pricedLine) reduce() {
	if p.written.DiscountKind != nil {
		p.DiscountKind = *p.written.DiscountKind
	}
	if written := lines.InputText(p.written.DiscountValue); written != "" {
		value, valid := lines.ParseMoney(written)
		if !valid {
			p.refuse("discount_value", mustBeMoney)
		} else {
			p.DiscountValue = value
		}
	}
	if p.DiscountKind == lines.NoDiscount {
		p.DiscountValue = decimal.Zero
	}
	if p.DiscountKind == lines.Percent && p.DiscountValue.GreaterThan(hundred) {
		p.refuse("discount_value", percentProblem)
	}
	if written := lines.InputText(p.written.TaxPercent); written != "" {
		percent, err := decimal.NewFromString(written)
		if percent = percent.RoundBank(4); err != nil || !validPercent(percent) {
			p.refuse("tax_percent", percentProblem)
		} else {
			p.TaxPercent = percent
		}
	}
}

func (p *pricedLine) repeat() {
	if written := lines.Recurrence(chosen(p.written.Recurrence)); written != "" {
		if written.Known() {
			p.Recurrence = written
		} else {
			p.refuse("recurrence", "must be none, monthly, quarterly or yearly")
		}
	}
	if written := lines.InputText(p.written.TermMonths); written != "" {
		if months, valid := lines.ParseTerm(written); valid {
			p.TermMonths = &months
		} else {
			p.refuse("term_months", lines.TermProblem)
		}
	}
	if p.Recurrence == lines.Once {
		p.TermMonths = nil
	}
}

func asWritten(rows []item) []itemRequest {
	written := make([]itemRequest, len(rows))
	for index := range rows {
		row := &rows[index]
		recurrence := string(row.Recurrence)
		written[index] = itemRequest{
			ProductID: row.ProductID, Name: &row.Name, Description: row.Description, Unit: row.Unit, Quantity: row.Quantity.String(), UnitPrice: lines.Money(row.UnitPrice),
			DiscountKind: &row.DiscountKind, DiscountValue: lines.Money(row.DiscountValue), TaxPercent: row.TaxPercent.String(), Recurrence: &recurrence,
		}
		if row.TermMonths != nil {
			written[index].TermMonths = *row.TermMonths
		}
	}
	return written
}

func fromLines(rows []lines.Item) []itemRequest {
	copied := make([]item, len(rows))
	for index := range rows {
		line := &rows[index].Line
		copied[index] = item{
			ProductID: line.ProductID, Name: line.Name, Unit: line.Unit, Quantity: line.Quantity, UnitPrice: line.UnitPrice, DiscountKind: line.DiscountKind,
			DiscountValue: line.DiscountValue, TaxPercent: line.TaxPercent, Recurrence: line.Recurrence, TermMonths: line.TermMonths,
		}
	}
	return asWritten(copied)
}

func (i *item) line() lines.Line {
	reduced := lines.Line{
		ProductID: i.ProductID, Name: i.Name, Unit: i.Unit, Quantity: i.Quantity, UnitPrice: i.UnitPrice, DiscountKind: lines.NoDiscount, DiscountValue: i.Discount.Add(i.Share),
		TaxPercent: i.TaxPercent, Recurrence: i.Recurrence, TermMonths: i.TermMonths,
	}
	if reduced.DiscountValue.IsPositive() {
		reduced.DiscountKind = lines.Fixed
	}
	return reduced
}
