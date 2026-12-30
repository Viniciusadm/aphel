package proposals

import (
	"context"
	"strconv"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/crm"
	lines "aphel/contracts/line_items"
	"aphel/fault"
	"aphel/field"
	"aphel/module"
	"aphel/organization"
	"aphel/portable"
	"aphel/query"
	"aphel/records"

	"github.com/shopspring/decimal"
)

type offered struct {
	name, unit          string
	quantity, unitPrice string
	discountKind        string
	percent, discount   string
	total               string
}

type offer struct {
	currency                  string
	rows                      []offered
	subtotal, discount, total string
}

type facts struct {
	*language
	issuer   string
	currency string
	zone     *time.Location
	today    clock.Day
	user     *person
	template string
	serial   uint32
	sample   bool

	deal, contact, company, quote map[string]any
	offer                         *offer
}

func tolerated(err error) bool {
	if err == nil {
		return false
	}
	kind := fault.From(err).Kind
	return kind == fault.NotFound || kind == fault.Forbidden
}

func loaded(ctx context.Context, kind string, written any) (map[string]any, error) {
	text, _ := written.(string)
	id, valid := clock.ParseID(text)
	if !valid {
		return nil, nil
	}
	entity, enabled, err := module.EnabledEntity(ctx, kind)
	if err != nil || !enabled {
		return nil, err
	}
	values, err := records.Load(ctx, entity, id)
	if tolerated(err) || err == nil && values == nil {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	written, err = portable.Plain(values)
	found, _ := written.(map[string]any)
	return found, err
}

func loadDeal(ctx context.Context, id string) (map[string]any, error) {
	deal, err := loaded(ctx, crm.Deal, id)
	if err == nil && deal == nil {
		err = dealMissing()
	}
	return deal, err
}

func loadQuote(ctx context.Context, id, deal string) (map[string]any, string, error) {
	quote, err := loaded(ctx, crm.Quote, id)
	if err != nil {
		return nil, "", err
	}
	written, _ := quote["deal_id"].(string)
	owner, valid := clock.ParseID(written)
	if !valid || deal != "" && deal != owner {
		return nil, "", quoteMissing()
	}
	return quote, owner, nil
}

func gather(ctx context.Context, template, dealID, quoteID string) (*facts, error) {
	found := &facts{template: template}
	var err error
	if quoteID != "" {
		if found.quote, dealID, err = loadQuote(ctx, quoteID, dealID); err != nil {
			return nil, err
		}
	}
	if found.sample = dealID == ""; !found.sample {
		if found.deal, err = loadDeal(ctx, dealID); err != nil {
			return nil, err
		}
	}
	profile, err := organization.Find(ctx)
	if err != nil {
		return nil, err
	}
	found.language, found.issuer, found.currency = languageOf(profile.Locale), profile.Name, profile.Currency
	if found.zone, err = query.Zone(ctx); err != nil {
		return nil, err
	}
	found.today = clock.DayOf(clock.Now().In(found.zone))
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if found.user, err = identity(ctx, scope); err != nil || found.sample {
		return found, err
	}
	return found, found.surround(ctx, dealID)
}

func (f *facts) surround(ctx context.Context, dealID string) (err error) {
	if f.contact, err = loaded(ctx, crm.Contact, f.deal["contact_id"]); err != nil {
		return err
	}
	company := f.deal["company_id"]
	if company == nil {
		company = f.contact["company_id"]
	}
	if f.company, err = loaded(ctx, crm.Company, company); err != nil {
		return err
	}
	if f.quote != nil {
		f.offer = quoted(f.quote)
		return nil
	}
	source, err := module.Require[lines.Lines](ctx, "", "line items are not enabled")
	if err != nil {
		return err
	}
	summary, err := source.Summary(ctx, change.Ref{Type: crm.Deal, ID: dealID})
	if tolerated(err) || err != nil && fault.From(err).Kind == fault.Validation {
		return nil
	}
	if err == nil {
		f.offer = listed(summary)
	}
	return err
}

func quoted(quote map[string]any) *offer {
	written := &offer{
		currency: plain(quote["currency"]), subtotal: plain(quote["subtotal"]),
		discount: plain(quote["discount_total"]), total: plain(quote["total"]),
	}
	items, _ := quote["items"].([]any)
	for _, each := range items {
		item, _ := each.(map[string]any)
		written.rows = append(written.rows, offered{
			name: plain(item["name"]), unit: plain(item["unit"]), quantity: plain(item["quantity"]), unitPrice: plain(item["unit_price"]),
			discountKind: plain(item["discount_type"]), percent: plain(item["discount_value"]), discount: plain(item["discount_amount"]), total: plain(item["total"]),
		})
	}
	return written
}

func listed(summary *lines.Summary) *offer {
	written := &offer{
		currency: summary.Currency, subtotal: lines.Money(summary.Subtotal), discount: lines.Money(summary.Discount), total: lines.Money(summary.Total),
		rows: make([]offered, len(summary.Items)),
	}
	for index := range summary.Items {
		item := &summary.Items[index]
		row := offered{
			name: item.Line.Name, quantity: item.Line.Quantity.String(), unitPrice: lines.Money(item.Line.UnitPrice), discountKind: string(item.Line.DiscountKind),
			percent: lines.Money(item.Line.DiscountValue), discount: lines.Money(decimal.Zero), total: lines.Money(item.Total),
		}
		if item.Line.Unit != nil {
			row.unit = *item.Line.Unit
		}
		if amounts, err := item.Line.Amounts(); err == nil {
			row.discount = lines.Money(amounts.Discount)
		}
		written.rows[index] = row
	}
	return written
}

func (o *offer) taxes() string {
	amount := func(written string) decimal.Decimal {
		value, _ := decimal.NewFromString(written)
		return value
	}
	return decimal.Max(decimal.Zero, amount(o.total).Sub(amount(o.subtotal)).Add(amount(o.discount))).String()
}

func (f *facts) charged() string {
	if f.offer != nil && f.offer.currency != "" {
		return f.offer.currency
	}
	if currency, given := f.deal["currency"].(string); given {
		return currency
	}
	return f.currency
}

func (f *facts) resolve(path string, known *catalog) string {
	switch path {
	case todayPath:
		return f.today.Format(f.date)
	case "organization.name":
		return f.issuer
	case "user.name":
		return f.user.called()
	case "user.email":
		return f.user.address()
	case "proposal.template":
		return f.template
	case "proposal.number":
		if f.serial > 0 {
			return numbered(f.serial)
		}
		return "[" + path + "]"
	}
	if f.sample {
		return "[" + path + "]"
	}
	group, key, _ := strings.Cut(path, ".")
	switch group {
	case "owner":
		if key == "name" {
			return f.text(f.deal["owner"])
		}
	case quoteGroup:
		return f.ofQuote(key)
	case itemsGroup:
		return f.ofItems(key)
	case dealGroup:
		if status, given := f.deal[key].(string); given && key == "status" {
			if label, listed := f.statuses[status]; listed {
				return label
			}
			return status
		}
		return f.ofRecord(f.deal, key, known.typeOf(path))
	case contactGroup:
		return f.ofRecord(f.contact, key, known.typeOf(path))
	case companyGroup:
		return f.ofRecord(f.company, key, known.typeOf(path))
	}
	return ""
}

func (f *facts) ofQuote(key string) string {
	value := f.quote[key]
	if value == nil {
		return ""
	}
	switch key {
	case "subtotal", "discount_total", "tax_total", "total":
		return f.money(plain(value), f.charged())
	case "valid_until":
		return f.day(plain(value), f.zone)
	}
	return f.text(value)
}

func (f *facts) ofItems(key string) string {
	if f.offer == nil {
		return ""
	}
	switch key {
	case "count":
		return strconv.Itoa(len(f.offer.rows))
	case "subtotal":
		return f.money(f.offer.subtotal, f.charged())
	case "discount_total":
		return f.money(f.offer.discount, f.charged())
	case "total":
		return f.money(f.offer.total, f.charged())
	}
	return ""
}

func (f *facts) ofRecord(values map[string]any, key string, kind field.Type) string {
	if related, reference := strings.CutSuffix(key, "_id"); reference {
		if shown, expanded := values[related].(map[string]any); expanded {
			return f.text(shown)
		}
	}
	value := values[key]
	if _, nested := value.(map[string]any); nested || value == nil {
		custom, _ := values["custom_fields"].(map[string]any)
		if value = custom[key]; value == nil {
			return ""
		}
	}
	switch kind {
	case field.Currency:
		return f.priced(value)
	case field.Number:
		return f.number(plain(value))
	case field.Date:
		return f.day(plain(value), f.zone)
	case field.DateTime:
		return f.instant(plain(value), f.zone)
	}
	return f.text(value)
}

func (f *facts) priced(value any) string {
	price, detailed := value.(map[string]any)
	if !detailed {
		return f.money(plain(value), f.charged())
	}
	if price["amount"] == nil {
		return ""
	}
	currency, given := price["currency"].(string)
	if !given {
		currency = f.charged()
	}
	return f.money(plain(price["amount"]), currency)
}
