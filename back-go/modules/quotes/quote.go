package quotes

import (
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/crm"
	lines "aphel/contracts/line_items"
	"aphel/fault"
	"aphel/field"
	"aphel/table"

	"github.com/shopspring/decimal"
)

type status string

const (
	drafting status = "draft"
	pending  status = "pending_approval"
	approved status = "approved"
	sent     status = "sent"
	accepted status = "accepted"
	rejected status = "rejected"
	expired  status = "expired"
)

func (status) Choices() []string {
	return []string{string(drafting), string(pending), string(approved), string(sent), string(accepted), string(rejected), string(expired)}
}

func (s status) sendable() bool { return s == drafting || s == approved || s == sent }

type quote struct {
	ID              string          `db:"id,key"`
	DealID          string          `db:"deal_id,fixed"`
	Number          int64           `db:"number,fixed"`
	Version         int64           `db:"version,fixed"`
	Current         bool            `db:"is_current,fixed"`
	Title           string          `db:"title"`
	Status          status          `db:"status"`
	OwnerID         *string         `db:"owner_id"`
	ContactID       *string         `db:"contact_id"`
	CompanyID       *string         `db:"company_id"`
	Currency        string          `db:"currency,fixed"`
	ListID          *string         `db:"price_list_id"`
	ValidUntil      *clock.Day      `db:"valid_until"`
	Terms           *string         `db:"terms"`
	Notes           *string         `db:"notes"`
	DiscountKind    lines.Discount  `db:"discount_type"`
	DiscountValue   decimal.Decimal `db:"discount_value"`
	Subtotal        decimal.Decimal `db:"subtotal"`
	DiscountTotal   decimal.Decimal `db:"discount_total"`
	TaxTotal        decimal.Decimal `db:"tax_total"`
	Total           decimal.Decimal `db:"total"`
	Exceeds         bool            `db:"exceeds_discount_limit"`
	PublicKey       *string         `db:"public_key"`
	SentAt          *clock.Moment   `db:"sent_at"`
	SentBy          *string         `db:"sent_by"`
	ViewedAt        *clock.Moment   `db:"viewed_at"`
	AcceptedAt      *clock.Moment   `db:"accepted_at"`
	AcceptedName    *string         `db:"accepted_name"`
	AcceptedEmail   *string         `db:"accepted_email"`
	AcceptedIP      *string         `db:"accepted_ip"`
	AcceptedAgent   *string         `db:"accepted_user_agent"`
	AcceptedBy      *string         `db:"accepted_by"`
	RejectedAt      *clock.Moment   `db:"rejected_at"`
	RejectionReason *string         `db:"rejection_reason"`
	ExpiredAt       *clock.Moment   `db:"expired_at"`
	SyncedAt        *clock.Moment   `db:"deal_synced_at"`
	SyncError       *string         `db:"deal_sync_error"`
	CreatedBy       *string         `db:"created_by,fixed"`
	CreatedAt       clock.Moment    `db:"created_at"`
	UpdatedAt       clock.Moment    `db:"updated_at"`
}

type component struct {
	ProductID *string `json:"product_id"`
	Name      string  `json:"name"`
	Code      *string `json:"code"`
	Quantity  string  `json:"quantity"`
	UnitPrice string  `json:"unit_price"`
}

type item struct {
	ID            string           `db:"id,key"`
	QuoteID       string           `db:"quote_id"`
	Position      int              `db:"position"`
	ProductID     *string          `db:"product_id"`
	Name          string           `db:"name"`
	Description   *string          `db:"description"`
	Unit          *string          `db:"unit"`
	Quantity      decimal.Decimal  `db:"quantity"`
	UnitPrice     decimal.Decimal  `db:"unit_price"`
	DiscountKind  lines.Discount   `db:"discount_type"`
	DiscountValue decimal.Decimal  `db:"discount_value"`
	TaxPercent    decimal.Decimal  `db:"tax_percent"`
	Recurrence    lines.Recurrence `db:"recurrence"`
	TermMonths    *int             `db:"term_months"`
	Components    []component      `db:"components"`
	Gross         decimal.Decimal  `db:"gross"`
	Discount      decimal.Decimal  `db:"discount_amount"`
	Share         decimal.Decimal  `db:"total_discount_share"`
	Tax           decimal.Decimal  `db:"tax_amount"`
	Total         decimal.Decimal  `db:"total"`
	CreatedAt     clock.Moment     `db:"created_at"`
	UpdatedAt     clock.Moment     `db:"updated_at"`
}

var (
	quotes = table.New[quote](quotesTable)
	items  = table.New[item]("quote_items")
)

func missing() error { return fault.New(fault.NotFound, "quote_not_found", "quote was not found") }

func notCurrent(message string) error { return fault.New(fault.Conflict, codeNotCurrent, message) }

func (q *quote) ref() change.Ref { return change.Ref{Type: kind, ID: q.ID} }

func (q *quote) lapsed(today clock.Day) bool {
	return q.ValidUntil != nil && q.ValidUntil.Before(today.Time)
}

func (q *quote) responsible() *string {
	if q.OwnerID != nil {
		return q.OwnerID
	}
	return q.CreatedBy
}

func (q *quote) snapshot() map[string]any {
	return map[string]any{
		"title": q.Title, "number": q.Number, "version": q.Version, "is_current": q.Current, "status": q.Status,
		"deal_id": q.DealID, "contact_id": q.ContactID, "company_id": q.CompanyID, "owner_id": q.OwnerID,
		"currency": q.Currency, "price_list_id": q.ListID, "valid_until": q.ValidUntil, "terms": q.Terms, "notes": q.Notes,
		"discount_type": q.DiscountKind, "discount_value": lines.Money(q.DiscountValue), "subtotal": lines.Money(q.Subtotal),
		"discount_total": lines.Money(q.DiscountTotal), "tax_total": lines.Money(q.TaxTotal), "total": lines.Money(q.Total),
		"exceeds_discount_limit": q.Exceeds,
	}
}

func (q *quote) snapshotWith(rows []item) map[string]any {
	shown := make([]any, len(rows))
	for index := range rows {
		row := &rows[index]
		shown[index] = map[string]any{
			"product_id": row.ProductID, "name": row.Name, "quantity": field.DecimalJSON(row.Quantity), "unit_price": lines.Money(row.UnitPrice),
			"discount_type": row.DiscountKind, "discount_value": lines.Money(row.DiscountValue), "tax_percent": field.DecimalJSON(row.TaxPercent),
			"total": lines.Money(row.Total),
		}
	}
	snapshot := q.snapshot()
	snapshot["items"] = shown
	return snapshot
}

func with(content map[string]any, extra ...map[string]any) map[string]any {
	for _, more := range extra {
		for key, value := range more {
			content[key] = value
		}
	}
	return content
}

func (q *quote) payload(extra ...map[string]any) map[string]any {
	return with(map[string]any{
		"number": q.Number, "version": q.Version, "title": q.Title, "status": q.Status, "deal_id": q.DealID, "owner_id": q.OwnerID,
		"currency": q.Currency, "total": lines.Money(q.Total), "records": []change.Ref{{Type: crm.Deal, ID: q.DealID}},
	}, extra...)
}

func (q *quote) dealPayload(extra map[string]any) map[string]any {
	return with(map[string]any{
		"quote_id": q.ID, "number": q.Number, "version": q.Version, "title": q.Title, "currency": q.Currency, "total": lines.Money(q.Total),
	}, extra)
}

func became(from, to status) []change.Field {
	return []change.Field{{Field: "status", Old: from, New: to}}
}
