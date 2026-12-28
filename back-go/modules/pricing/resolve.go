package pricing

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/clock"
	catalog "aphel/contracts/catalog_items"
	lines "aphel/contracts/line_items"
	"aphel/contracts/money"
	"aphel/contracts/organizations"
	"aphel/contracts/pricing"
	"aphel/fault"
	"aphel/module"
	"aphel/organization"
	"aphel/query"

	"github.com/shopspring/decimal"
)

type resolver struct{}

func (l *List) summary() *pricing.Summary {
	return &pricing.Summary{ID: l.ID, Name: l.Name, Currency: l.Currency}
}

func (resolver) Find(ctx context.Context, id string) (*pricing.Summary, error) {
	list, err := findList(ctx, id)
	if err != nil || list == nil {
		return nil, err
	}
	return list.summary(), nil
}

type candidate struct {
	*List
	named bool
}

func (c candidate) compare(other candidate) int {
	if byStart := compareDays(c.ValidFrom, other.ValidFrom); byStart != 0 {
		return byStart
	}
	return c.CreatedAt.Compare(other.CreatedAt.Time)
}

func compareDays(left, right *clock.Day) int {
	switch {
	case left == nil && right == nil:
		return 0
	case left == nil:
		return -1
	case right == nil:
		return 1
	}
	return left.Compare(right.Time)
}

func (resolver) DefaultFor(ctx context.Context, selection pricing.Selection) (*pricing.Summary, error) {
	known, err := candidates(ctx, selection.Currency, clock.DayOf(selection.On), selection.CompanyID)
	if err != nil {
		return nil, err
	}
	if selection.CompanyID != nil {
		slices.SortStableFunc(known, func(left, right candidate) int { return right.compare(left) })
		found, err := specific(ctx, known, *selection.CompanyID)
		if err != nil || found != nil {
			return found, err
		}
	}
	for _, list := range known {
		if list.Default {
			return list.summary(), nil
		}
	}
	return nil, nil
}

func specific(ctx context.Context, known []candidate, company string) (*pricing.Summary, error) {
	for _, list := range known {
		if list.AppliesTo == SomeCompanies && list.named {
			return list.summary(), nil
		}
	}
	for _, list := range known {
		if list.AppliesTo != OneSegment || list.SegmentID == nil {
			continue
		}
		member, err := inSegment(ctx, *list.SegmentID, company)
		if err != nil {
			return nil, err
		}
		if member {
			return list.summary(), nil
		}
	}
	return nil, nil
}

func inSegment(ctx context.Context, segment, company string) (bool, error) {
	entity, enabled, err := module.EnabledEntity(ctx, organizations.Record)
	if err != nil || !enabled {
		return false, err
	}
	membership := query.And(*query.Where("segment", query.InSavedFilter, segment), *query.Where("id", query.Eq, company))
	found, _, err := query.List(access.With(ctx, access.System()), entity, &query.Query{Filter: membership, Archived: query.WithoutArchived, Limit: 1})
	if failure := fault.From(err); err != nil && failure.Kind == fault.Validation {
		return false, nil
	}
	return len(found) > 0, err
}

func (resolver) Price(ctx context.Context, request pricing.Request) (*pricing.Resolved, error) {
	list, err := findList(ctx, request.ListID)
	if err != nil || list == nil || !list.validOn(clock.DayOf(request.On)) {
		return nil, err
	}
	references, err := catalog.ReferencesOf(ctx)
	if err != nil {
		return nil, err
	}
	existing, err := references.Existing(ctx, []string{request.ProductID})
	if err != nil || len(existing) == 0 {
		return nil, err
	}
	entries, err := entriesOf(ctx, list.ID, existing)
	if err != nil {
		return nil, err
	}
	tier := tierFor(entries, request.ProductID, request.Quantity)
	if tier == nil {
		return nil, nil
	}
	return &pricing.Resolved{ListID: list.ID, ProductID: request.ProductID, UnitPrice: tier.unitPrice, Currency: list.Currency}, nil
}

type prices struct {
	list    *List
	entries []entry
}

func pricesOf(ctx context.Context, listID *string, products map[string]lines.CatalogItem) (*prices, error) {
	known := &prices{}
	if listID == nil {
		return known, nil
	}
	list, err := findList(ctx, *listID)
	if err != nil || list == nil {
		return known, err
	}
	known.list = list
	profile, err := organization.Find(ctx)
	if err != nil {
		return nil, err
	}
	if !list.validOn(money.Today(profile.Timezone, clock.Now())) {
		return known, nil
	}
	ids := make([]string, 0, len(products))
	for id := range products {
		ids = append(ids, id)
	}
	known.entries, err = entriesOf(ctx, list.ID, ids)
	return known, err
}

func (p *prices) unit(product *lines.CatalogItem, quantity decimal.Decimal) decimal.Decimal {
	if tier := tierFor(p.entries, product.ID, quantity); tier != nil {
		return tier.unitPrice
	}
	return product.Price
}

type limitReader struct{}

func (limitReader) MaxDiscount(ctx context.Context, userID string) (*decimal.Decimal, error) {
	return limitOf(ctx, userID)
}

type expander struct{}

func (expander) Expand(ctx context.Context, productID string, listID *string) (*pricing.Expansion, error) {
	found, err := bundleOf(ctx, productID)
	if err != nil || found == nil {
		return nil, err
	}
	return found.expand(ctx, listID)
}

type resolveInput struct {
	ProductID string  `json:"product_id"`
	ListID    *string `json:"price_list_id"`
	Currency  *string `json:"currency"`
	CompanyID *string `json:"company_id"`
	Quantity  *any    `json:"quantity"`
	On        *string `json:"on"`
}

func invalidRequest(field, problem string) error {
	return fault.Field("invalid price request", field, problem)
}

func identified(written, field string) (string, error) {
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return "", invalidRequest(field, "must be a valid id")
	}
	return id, nil
}

func (i *resolveInput) list(ctx context.Context, on time.Time) (*pricing.Summary, error) {
	if i.ListID != nil {
		id, err := identified(*i.ListID, "price_list_id")
		if err != nil {
			return nil, err
		}
		return resolver{}.Find(ctx, id)
	}
	selection := pricing.Selection{On: on}
	valid := i.Currency != nil
	if valid {
		selection.Currency, valid = money.Code(*i.Currency)
	}
	if !valid {
		return nil, invalidRequest("currency", "is required when price_list_id is omitted")
	}
	if i.CompanyID != nil {
		id, err := identified(*i.CompanyID, "company_id")
		if err != nil {
			return nil, err
		}
		selection.CompanyID = &id
	}
	return resolver{}.DefaultFor(ctx, selection)
}

func (i *resolveInput) count() (decimal.Decimal, error) {
	if i.Quantity == nil {
		return decimal.NewFromInt(1), nil
	}
	amount, valid := lines.ParseMoney(lines.InputText(*i.Quantity))
	if valid {
		amount, valid = lines.NormalizeQuantity(amount)
	}
	if !valid {
		return amount, invalidRequest("quantity", "must be a positive number")
	}
	return amount, nil
}

func resolvePrice(ctx context.Context, input resolveInput) (map[string]any, error) {
	if _, err := allowed(ctx, catalog.Read); err != nil {
		return nil, err
	}
	product, err := identified(input.ProductID, "product_id")
	if err != nil {
		return nil, err
	}
	quantity, err := input.count()
	if err != nil {
		return nil, err
	}
	on, valid := clock.ParseDay(cmp.Or(optionalText(input.On), clock.DayOf(clock.Now()).String()))
	if !valid {
		return nil, invalidRequest("on", dateProblem)
	}
	list, err := input.list(ctx, on.Time)
	if err != nil {
		return nil, err
	}
	if list == nil {
		return map[string]any{"price_list": nil, "unit_price": nil}, nil
	}
	price, err := resolver{}.Price(ctx, pricing.Request{ListID: list.ID, ProductID: product, Quantity: quantity, On: on.Time})
	if err != nil {
		return nil, err
	}
	answer := map[string]any{
		"price_list": map[string]any{"id": list.ID, "name": list.Name, "currency": list.Currency},
		"product_id": product, "quantity": quantity.String(), "on": on.String(), "unit_price": nil, "currency": nil,
	}
	if price != nil {
		answer["unit_price"], answer["currency"] = lines.Money(price.UnitPrice), price.Currency
	}
	return answer, nil
}

func optionalText(written *string) string {
	if text := optional(written); text != nil {
		return *text
	}
	return ""
}
