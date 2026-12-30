package quotes

import (
	"aphel/access"
	"aphel/contracts/crm"
	"aphel/field"
	"aphel/record"
	"aphel/records"
)

const (
	kind        = crm.Quote
	quotesTable = "quotes"
	invalid     = "invalid quote"

	titleField    = "title"
	ownerField    = "owner_id"
	validField    = "valid_until"
	statusField   = "status"
	termsField    = "terms"
	notesField    = "notes"
	dealField     = "deal_id"
	contactField  = "contact_id"
	companyField  = "company_id"
	subtotalField = "subtotal"
	discountField = "discount_total"
	taxField      = "tax_total"
	totalField    = "total"

	codeNotCurrent = "quote_not_current"
	codeTransition = "quote_invalid_transition"
	codeAccepted   = "quote_already_accepted"
	codeExpired    = "quote_expired"
)

type tint struct {
	value  status
	labels field.Labels
	color  string
}

var situations = []tint{
	{drafting, field.Localized("Draft", "Rascunho"), "#6e7781"},
	{pending, field.Localized("Pending approval", "Em aprovação"), "#bf8700"},
	{approved, field.Localized("Approved", "Aprovada"), "#1f6feb"},
	{sent, field.Localized("Sent", "Enviada"), "#8250df"},
	{accepted, field.Localized("Accepted", "Aceita"), "#1a7f37"},
	{rejected, field.Localized("Rejected", "Recusada"), "#cf222e"},
	{expired, field.Localized("Expired", "Expirada"), "#57606a"},
}

func labelOf(state status) field.Labels {
	for _, known := range situations {
		if known.value == state {
			return known.labels
		}
	}
	return nil
}

func declared(key, english, portuguese string, shape field.Type) record.Field {
	return record.Field{Key: key, Labels: field.Localized(english, portuguese), Type: shape}
}

func quoteFields() []record.Field {
	title := declared(titleField, "Title", "Título", field.Text)
	title.Required, title.Searchable = true, true
	state := declared(statusField, "Status", "Situação", field.Select)
	for _, known := range situations {
		state.Options = append(state.Options, field.Choice{Value: string(known.value), Labels: known.labels, Color: known.color})
	}
	return []record.Field{
		title,
		declared("number", "Number", "Número", field.Number),
		declared("version", "Version", "Versão", field.Number),
		declared("is_current", "Current version", "Versão atual", field.Checkbox),
		state,
		record.Lookup(dealField, field.Localized("Deal", "Oportunidade"), crm.Deal),
		record.Lookup(contactField, field.Localized("Contact", "Contato"), crm.Contact),
		record.Lookup(companyField, field.Localized("Company", "Empresa"), crm.Company),
		declared(ownerField, "Owner", "Responsável", field.User),
		declared("currency", "Currency", "Moeda", field.Text),
		declared(subtotalField, "Subtotal", "Subtotal", field.Currency),
		declared(discountField, "Discounts", "Descontos", field.Currency),
		declared(taxField, "Taxes", "Impostos", field.Currency),
		declared(totalField, "Total", "Total", field.Currency),
		declared(validField, "Valid until", "Válida até", field.Date),
		declared("exceeds_discount_limit", "Discount above limit", "Desconto acima do limite", field.Checkbox),
		declared("sent_at", "Sent at", "Enviada em", field.DateTime),
		declared("accepted_at", "Accepted at", "Aceita em", field.DateTime),
		declared("rejected_at", "Rejected at", "Recusada em", field.DateTime),
		declared("created_by", "Created by", "Criada por", field.User),
		declared("created_at", "Created at", "Criada em", field.DateTime),
		declared("updated_at", "Updated at", "Atualizada em", field.DateTime),
	}
}

var entity = &record.Entity{
	Type: kind, Event: "quote", Table: quotesTable, Storage: record.Native, Title: titleField, OwnerColumn: ownerField, DeletedColumn: "deleted_at",
	Read: crm.ReadQuotes, Create: crm.CreateQuotes, Update: crm.UpdateQuotes, Delete: crm.DeleteQuotes,
	Fields: quoteFields(),
	Relations: []record.Relation{
		record.One("deal", field.Localized("Deal", "Oportunidade"), crm.Deal, dealField),
		record.One("contact", field.Localized("Contact", "Contato"), crm.Contact, contactField),
		record.One("company", field.Localized("Company", "Empresa"), crm.Company, companyField),
	},
	Traits: record.Flags("validation_rules.subject").With(record.Traits{
		record.PluralLabels: field.Localized("Quotes", "Cotações"), record.SingularLabels: field.Localized("Quote", "Cotação"),
	}),
}

func denied(access.Permission) error { return missing() }

var handler = &records.Kind{
	Invalid:  invalid,
	Together: true,
	Missing:  missing,
	Denied:   denied,
	Resolved: resolvedFields(),
	Computed: []string{
		"number", "version", "is_current", statusField, dealField, contactField, companyField, "currency", ownerField, validField, "created_by", "created_at", "updated_at",
	},
	Beside: &records.Beside{Columns: quotes.ColumnsOf("r"), New: func() (any, []any) {
		row := &quote{}
		return row, quotes.Targets(row)
	}},
	Body:     readBody,
	Prepare:  prepare,
	Columns:  columns,
	Storing:  storing,
	Removed:  removed,
	Payload:  payloadOf,
	Announce: announce,
	Show:     show,
	Routed:   summarize,
}

func resolvedFields() []string {
	keys := []string{}
	for _, known := range quoteFields() {
		keys = append(keys, known.Key)
	}
	return keys
}

func init() { entity.Handler = handler }
