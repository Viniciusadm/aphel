package line_items

import (
	"net/http"

	"aphel/change"
	"aphel/clock"
	lines "aphel/contracts/line_items"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/record"

	"github.com/shopspring/decimal"
)

type itemResponse struct {
	ID             string           `json:"id"`
	RecordType     string           `json:"record_type"`
	RecordID       string           `json:"record_id"`
	ProductID      *string          `json:"product_id"`
	Name           string           `json:"name"`
	Unit           *string          `json:"unit"`
	Quantity       string           `json:"quantity"`
	UnitPrice      string           `json:"unit_price"`
	DiscountType   lines.Discount   `json:"discount_type"`
	DiscountValue  string           `json:"discount_value"`
	TaxPercent     string           `json:"tax_percent"`
	Tax            string           `json:"tax"`
	Gross          string           `json:"gross"`
	DiscountAmount string           `json:"discount_amount"`
	Total          string           `json:"total"`
	Recurrence     lines.Recurrence `json:"recurrence"`
	TermMonths     *int             `json:"term_months"`
	MonthlyAmount  *string          `json:"monthly_amount"`
	AmountBase     *string          `json:"amount_base"`
	ExchangeRate   *string          `json:"exchange_rate"`
	Position       int              `json:"position"`
	CreatedBy      *string          `json:"created_by"`
	CreatedAt      string           `json:"created_at"`
	UpdatedAt      string           `json:"updated_at"`
}

type summaryResponse struct {
	RecordType    string           `json:"record_type"`
	RecordID      string           `json:"record_id"`
	Currency      string           `json:"currency"`
	Items         []itemResponse   `json:"items"`
	Subtotal      string           `json:"subtotal"`
	DiscountTotal string           `json:"discount_total"`
	Total         string           `json:"total"`
	RecordAmount  *string          `json:"record_amount"`
	AmountMode    lines.AmountMode `json:"amount_mode"`
	AmountManaged bool             `json:"amount_managed"`
	CanApplyTotal bool             `json:"can_apply_total"`
}

func subjectOf(kind, id string) (change.Ref, error) {
	if !record.ValidType(kind) {
		return change.Ref{}, fault.New(fault.Validation, "", "record type must be lowercase letters, digits, dots or underscores and start with a letter (max 64)")
	}
	known, valid := clock.ParseID(id)
	if !valid {
		return change.Ref{}, fault.New(fault.Validation, "", "record id must be a UUID")
	}
	return change.Ref{Type: kind, ID: known}, nil
}

func written[T any](w http.ResponseWriter, r *http.Request) (change.Ref, *T, error) {
	request, err := httpapi.Body[T](w, r)
	if err != nil {
		return change.Ref{}, nil, err
	}
	subject, err := subjectOf(r.PathValue("record_type"), r.PathValue("record_id"))
	return subject, &request, err
}

func moneyText(value *decimal.Decimal) *string {
	if value == nil {
		return nil
	}
	return new(lines.Money(*value))
}

func responseOf(item *lines.Item) itemResponse {
	line, amounts := &item.Line, amountsOf(item)
	shown := itemResponse{
		ID: item.ID, RecordType: item.Record.Type, RecordID: item.Record.ID, ProductID: line.ProductID, Name: line.Name, Unit: line.Unit,
		Quantity: line.Quantity.String(), UnitPrice: lines.Money(line.UnitPrice), DiscountType: line.DiscountKind, DiscountValue: lines.Money(line.DiscountValue),
		TaxPercent: line.TaxPercent.String(), Tax: lines.Money(amounts.Tax), Gross: lines.Money(amounts.Gross), DiscountAmount: lines.Money(amounts.Discount),
		Total: lines.Money(item.Total), Recurrence: line.Recurrence, TermMonths: line.TermMonths, AmountBase: moneyText(item.AmountBase),
		Position: item.Position, CreatedBy: item.CreatedBy, CreatedAt: clock.Text(item.CreatedAt), UpdatedAt: clock.Text(item.UpdatedAt),
	}
	if monthly, recurring := item.MonthlyAmount(); recurring {
		shown.MonthlyAmount = moneyText(&monthly)
	}
	if item.Rate != nil {
		shown.ExchangeRate = new(item.Rate.String())
	}
	return shown
}

func shownItem(item *lines.Item, err error) (itemResponse, error) {
	if err != nil {
		return itemResponse{}, err
	}
	return responseOf(item), nil
}

func (s *summary) managed() bool {
	return s.mode == lines.FromItems && len(s.items) > 0 && s.host.projects
}

func shownSummary(s *summary, err error) (*summaryResponse, error) {
	if err != nil {
		return nil, err
	}
	shown := &summaryResponse{
		RecordType: s.host.record.Type, RecordID: s.host.record.ID, Currency: s.host.currency, Items: make([]itemResponse, len(s.items)),
		Subtotal: lines.Money(s.subtotal), DiscountTotal: lines.Money(s.discount), Total: lines.Money(s.total), RecordAmount: moneyText(s.host.amount),
		AmountMode: s.mode, AmountManaged: s.managed(), CanApplyTotal: s.host.projects,
	}
	for index := range s.items {
		shown.Items[index] = responseOf(&s.items[index])
	}
	return shown, nil
}
