package quotes

import (
	"context"

	"aphel/clock"
	"aphel/contracts/crm"
	lines "aphel/contracts/line_items"
	"aphel/fields"
	"aphel/payload"
	"aphel/record"
	"aphel/records"

	"github.com/shopspring/decimal"
)

type summary struct {
	ID         string        `json:"id"`
	Number     int64         `json:"number"`
	Version    int64         `json:"version"`
	Current    bool          `json:"is_current"`
	Title      string        `json:"title"`
	Status     status        `json:"status"`
	DealID     string        `json:"deal_id"`
	OwnerID    *string       `json:"owner_id"`
	ContactID  *string       `json:"contact_id"`
	CompanyID  *string       `json:"company_id"`
	Currency   string        `json:"currency"`
	ListID     *string       `json:"price_list_id"`
	ValidUntil *clock.Day    `json:"valid_until"`
	Subtotal   string        `json:"subtotal"`
	Discount   string        `json:"discount_total"`
	Tax        string        `json:"tax_total"`
	Total      string        `json:"total"`
	Exceeds    bool          `json:"exceeds_discount_limit"`
	SentAt     *clock.Moment `json:"sent_at"`
	ViewedAt   *clock.Moment `json:"viewed_at"`
	AcceptedAt *clock.Moment `json:"accepted_at"`
	RejectedAt *clock.Moment `json:"rejected_at"`
	ExpiredAt  *clock.Moment `json:"expired_at"`
	CreatedBy  *string       `json:"created_by"`
	CreatedAt  clock.Moment  `json:"created_at"`
	UpdatedAt  clock.Moment  `json:"updated_at"`
	Custom     any           `json:"custom_fields"`
}

func (q *quote) summary(custom any) summary {
	return summary{
		ID: q.ID, Number: q.Number, Version: q.Version, Current: q.Current, Title: q.Title, Status: q.Status, DealID: q.DealID, OwnerID: q.OwnerID,
		ContactID: q.ContactID, CompanyID: q.CompanyID, Currency: q.Currency, ListID: q.ListID, ValidUntil: q.ValidUntil, Subtotal: lines.Money(q.Subtotal),
		Discount: lines.Money(q.DiscountTotal), Tax: lines.Money(q.TaxTotal), Total: lines.Money(q.Total), Exceeds: q.Exceeds, SentAt: q.SentAt, ViewedAt: q.ViewedAt,
		AcceptedAt: q.AcceptedAt, RejectedAt: q.RejectedAt, ExpiredAt: q.ExpiredAt, CreatedBy: q.CreatedBy, CreatedAt: q.CreatedAt, UpdatedAt: q.UpdatedAt, Custom: custom,
	}
}

type itemContent struct {
	Name          string         `json:"name"`
	Description   *string        `json:"description"`
	Unit          *string        `json:"unit"`
	Quantity      string         `json:"quantity"`
	UnitPrice     string         `json:"unit_price"`
	DiscountKind  lines.Discount `json:"discount_type"`
	DiscountValue string         `json:"discount_value"`
	Discount      string         `json:"discount_amount"`
	TaxPercent    string         `json:"tax_percent"`
	Tax           string         `json:"tax_amount"`
	Total         string         `json:"total"`
	Components    []component    `json:"components"`
}

type itemView struct {
	itemContent
	ID         string           `json:"id"`
	Position   int              `json:"position"`
	ProductID  *string          `json:"product_id"`
	Recurrence lines.Recurrence `json:"recurrence"`
	TermMonths *int             `json:"term_months"`
	Gross      string           `json:"gross"`
	Share      string           `json:"total_discount_share"`
}

func (i *item) content() itemContent {
	return itemContent{
		Name: i.Name, Description: i.Description, Unit: i.Unit, Quantity: i.Quantity.String(), UnitPrice: lines.Money(i.UnitPrice), DiscountKind: i.DiscountKind,
		DiscountValue: lines.Money(i.DiscountValue), Discount: lines.Money(i.Discount), TaxPercent: i.TaxPercent.String(), Tax: lines.Money(i.Tax),
		Total: lines.Money(i.Total), Components: append([]component{}, i.Components...),
	}
}

func (i *item) view() itemView {
	return itemView{
		itemContent: i.content(), ID: i.ID, Position: i.Position, ProductID: i.ProductID, Recurrence: i.Recurrence, TermMonths: i.TermMonths,
		Gross: lines.Money(i.Gross), Share: lines.Money(i.Share),
	}
}

type versionView struct {
	ID        string       `json:"id"`
	Version   int64        `json:"version"`
	Status    status       `json:"status"`
	Total     string       `json:"total"`
	Current   bool         `json:"is_current"`
	CreatedAt clock.Moment `json:"created_at"`
}

func (v *version) view() versionView {
	return versionView{v.ID, v.Version, v.Status, lines.Money(v.Total), v.Current, v.CreatedAt}
}

type acceptanceView struct {
	Name       string        `json:"name"`
	Email      string        `json:"email"`
	IP         *string       `json:"ip"`
	Agent      *string       `json:"user_agent"`
	AcceptedAt *clock.Moment `json:"accepted_at"`
	RecordedBy *string       `json:"recorded_by"`
}

type detail struct {
	summary
	Terms           *string         `json:"terms"`
	Notes           *string         `json:"notes"`
	DiscountKind    lines.Discount  `json:"discount_type"`
	DiscountValue   string          `json:"discount_value"`
	Items           []itemView      `json:"items"`
	ItemsDiscount   string          `json:"items_discount"`
	TotalDiscount   string          `json:"total_discount"`
	LargestDiscount string          `json:"max_discount_percent"`
	Limit           *string         `json:"discount_limit"`
	URL             *string         `json:"public_url"`
	SentBy          *string         `json:"sent_by"`
	Acceptance      *acceptanceView `json:"acceptance"`
	RejectionReason *string         `json:"rejection_reason"`
	SyncedAt        *clock.Moment   `json:"deal_synced_at"`
	SyncError       *string         `json:"deal_sync_error"`
	Versions        []versionView   `json:"versions"`
}

func percent(value decimal.Decimal) string { return value.String() }

func (q *quote) recount(rows []item) totals {
	copied := *q
	found, err := copied.add(append([]item{}, rows...))
	if err != nil {
		return totals{}
	}
	return found
}

func (q *quote) acceptance() *acceptanceView {
	if q.AcceptedName == nil {
		return nil
	}
	address := ""
	if q.AcceptedEmail != nil {
		address = *q.AcceptedEmail
	}
	return &acceptanceView{*q.AcceptedName, address, q.AcceptedIP, q.AcceptedAgent, q.AcceptedAt, q.AcceptedBy}
}

func (q *quote) detail(custom any, rows []item, versions []version) *detail {
	counted := q.recount(rows)
	shown := &detail{
		summary: q.summary(custom), Terms: q.Terms, Notes: q.Notes, DiscountKind: q.DiscountKind, DiscountValue: lines.Money(q.DiscountValue), Items: make([]itemView, len(rows)),
		ItemsDiscount: lines.Money(counted.itemsDiscount), TotalDiscount: lines.Money(counted.discount), LargestDiscount: percent(counted.largest(rows).RoundBank(2)),
		SentBy: q.SentBy, Acceptance: q.acceptance(), RejectionReason: q.RejectionReason, SyncedAt: q.SyncedAt, SyncError: q.SyncError, Versions: []versionView{},
	}
	for index := range rows {
		shown.Items[index] = rows[index].view()
	}
	for index := range versions {
		if versions[index].Number == q.Number {
			shown.Versions = append(shown.Versions, versions[index].view())
		}
	}
	return shown
}

func show(ctx context.Context, shown *record.Entity, ids []string) ([]record.Values, error) {
	found, beside, err := records.DetailsBeside(ctx, shown, ids)
	if err != nil || len(found) == 0 {
		return found, err
	}
	numbers := make([]int64, len(found))
	for index, one := range found {
		numbers[index] = beside[one["id"].(string)].(*quote).Number
	}
	rows, err := readItems(ctx, ids...)
	if err != nil {
		return nil, err
	}
	versions, err := readVersions(ctx, numbers...)
	if err != nil {
		return nil, err
	}
	grouped := map[string][]item{}
	for _, row := range rows {
		grouped[row.QuoteID] = append(grouped[row.QuoteID], row)
	}
	for index, one := range found {
		known := beside[one["id"].(string)].(*quote)
		content := known.detail(one[fields.CustomPrefix], grouped[known.ID], versions)
		limit, err := known.limit(ctx)
		if err != nil {
			return nil, err
		}
		if limit != nil {
			content.Limit = new(percent(*limit))
		}
		if content.URL, err = known.url(ctx); err != nil {
			return nil, err
		}
		if found[index], err = asValues(content); err != nil {
			return nil, err
		}
	}
	return found, records.Show(ctx, shown, found)
}

func asValues(content any) (values record.Values, err error) {
	return values, payload.Convert(content, &values)
}

func summarize(ctx context.Context, shown *record.Entity, ids []string) ([]record.Values, error) {
	found, beside, err := records.DetailsBeside(ctx, shown, ids)
	if err != nil {
		return nil, err
	}
	named := map[string][]string{}
	for _, one := range found {
		known := beside[one["id"].(string)].(*quote)
		named[crm.Deal] = append(named[crm.Deal], known.DealID)
		if known.CompanyID != nil {
			named[crm.Company] = append(named[crm.Company], *known.CompanyID)
		}
	}
	labels := map[string]map[string]records.Label{}
	for kind, wanted := range named {
		if labels[kind], err = records.Labels(ctx, kind, wanted); err != nil {
			return nil, err
		}
	}
	for index, one := range found {
		known := beside[one["id"].(string)].(*quote)
		if found[index], err = asValues(known.summary(one[fields.CustomPrefix])); err != nil {
			return nil, err
		}
		if label := labels[crm.Deal][known.DealID]; label.Title != nil {
			found[index]["deal_title"] = *label.Title
		}
		if known.CompanyID != nil {
			if label := labels[crm.Company][*known.CompanyID]; label.Title != nil {
				found[index]["company_name"] = *label.Title
			}
		}
	}
	return found, records.Show(ctx, shown, found)
}
