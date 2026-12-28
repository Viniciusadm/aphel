package catalog_items

import (
	"context"

	"aphel/access"
	catalog "aphel/contracts/catalog_items"
	"aphel/contracts/exports"
	"aphel/contracts/imports"
	lines "aphel/contracts/line_items"
	"aphel/contracts/money"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/native"
	"aphel/organization"
	"aphel/payload"
	"aphel/record"
	"aphel/records"

	"github.com/shopspring/decimal"
)

const (
	kind  = catalog.RecordType
	table = "products"

	nameField       = "name"
	codeField       = "code"
	priceField      = "price"
	currencyField   = "currency"
	unitField       = "unit"
	recurrenceField = "recurrence"
	termField       = "term_months"
	activeField     = "is_active"
	textField       = "description"
)

func declared(key, english, portuguese string, shape field.Type) record.Field {
	return record.Field{Key: key, Labels: field.Localized(english, portuguese), Type: shape}
}

func productFields() []record.Field {
	name, code := declared(nameField, "Name", "Nome", field.Text), declared(codeField, "Code", "Código", field.Text)
	name.Searchable, name.Required, code.Searchable = true, true, true
	recurrence := declared(recurrenceField, "Recurrence", "Recorrência", field.Select)
	recurrence.Options = []field.Choice{
		{Value: string(lines.Once), Labels: field.Localized("No recurrence", "Sem recorrência")},
		{Value: string(lines.Monthly), Labels: field.Localized("Monthly", "Mensal")},
		{Value: string(lines.Quarterly), Labels: field.Localized("Quarterly", "Trimestral")},
		{Value: string(lines.Yearly), Labels: field.Localized("Yearly", "Anual")},
	}
	author := declared("created_by", "Created by", "Criado por", field.User)
	author.ReadOnly = true
	return append([]record.Field{
		name, code,
		declared(priceField, "Price", "Preço", field.Currency),
		declared(currencyField, "Currency", "Moeda", field.Text),
		declared(unitField, "Unit", "Unidade", field.Text),
		recurrence,
		declared(termField, "Term (months)", "Prazo (meses)", field.Number),
		declared(activeField, "Active", "Ativo", field.Checkbox),
		declared(textField, "Description", "Descrição", field.LongText),
		author,
	}, record.Timestamps()...)
}

var entity = &record.Entity{
	Type: kind, Event: "product", Table: table, Storage: record.Native, Title: nameField, DeletedColumn: "deleted_at",
	Read: catalog.Read, Create: catalog.Create, Update: catalog.Update, Delete: catalog.Delete,
	Fields: productFields(),
	Traits: record.Flags("records.relatable", imports.Importable, exports.Exportable, "validation_rules.subject", record.PrimaryType).With(record.Traits{
		imports.FieldPolicy: imports.Policy{
			Excluded: []string{"created_by", "created_at", "updated_at"},
			Aliases: map[string][]string{
				nameField:     {"nome completo", "full name", "contato", "nome do contato"},
				textField:     {"descricao"},
				currencyField: {"moeda"},
			},
		},
		record.WebPath:        "catalog-items",
		record.PluralLabels:   field.Localized("Products", "Produtos"),
		record.SingularLabels: field.Localized("Product", "Produto"),
	}),
	Bulk:         []string{priceField, unitField, recurrenceField, termField, textField},
	Aliases:      []record.Alias{{Column: codeField, As: record.Exact}},
	RestoreOrder: 2,
}

var writing = &records.Kind{
	Invalid:  "invalid product",
	Missing:  catalog.ProductMissing,
	Together: true,
	Guard:    (*access.Scope).RequireOrganization,
	Parsers: map[string]records.Parser{
		nameField: native.Text(lines.LongestName), codeField: native.Text(64), textField: native.Text(native.LongText), unitField: native.Text(lines.LongestUnit),
		priceField: price, currencyField: currency, termField: term,
	},
	Body:    native.Body[request, *request],
	Prepare: complete,
	Columns: native.Author,
	Payload: payloadOf,
	Show:    show,
}

func init() { entity.Handler = writing }

type request struct {
	Name        payload.Optional[string]           `json:"name"`
	Code        payload.Optional[string]           `json:"code"`
	Description payload.Optional[string]           `json:"description"`
	Price       payload.Optional[any]              `json:"price"`
	Currency    payload.Optional[string]           `json:"currency"`
	Unit        payload.Optional[string]           `json:"unit"`
	Recurrence  payload.Optional[lines.Recurrence] `json:"recurrence"`
	TermMonths  payload.Optional[any]              `json:"term_months"`
	Active      payload.Optional[bool]             `json:"is_active"`
	Custom      *record.Values                     `json:"custom_fields"`
}

func (r *request) Input(owner *record.Entity) *records.Input {
	return native.InputOf(owner, r, r.Custom, nil)
}

func price(text string) (any, error) {
	amount, valid := lines.ParseMoney(text)
	if !valid {
		return nil, field.Problem("must be a non-negative number with at most 2 decimal places")
	}
	return field.DecimalJSON(amount), nil
}

func currency(text string) (any, error) {
	code, valid := money.Code(text)
	if !valid {
		return nil, field.Problem("must be an ISO 4217 code with three letters")
	}
	return code, nil
}

func term(text string) (any, error) {
	months, valid := lines.ParseTerm(text)
	if !valid {
		return nil, field.Problem(lines.TermProblem)
	}
	return int64(months), nil
}

func complete(ctx context.Context, tx *database.Tx, draft *record.Draft, problems *fault.Problems) (record.WriteHook, error) {
	values, before := draft.Values, record.Values{activeField: true}
	if draft.Mode == record.Updating {
		before = draft.Before.Values
	} else if values[currencyField] == nil {
		profile, err := organization.Find(ctx)
		if err != nil {
			return nil, err
		}
		before[currencyField] = profile.Currency
	}
	for key, otherwise := range map[string]any{
		priceField: int64(0), recurrenceField: string(lines.Once), currencyField: before[currencyField], activeField: before[activeField],
	} {
		if values[key] == nil {
			values[key] = otherwise
		}
	}
	if values[recurrenceField] == string(lines.Once) && !problems.On(termField) {
		values[termField] = nil
	}
	code, coded := values[codeField].(string)
	if !coded || problems.On(codeField) || draft.Mode == record.Updating && before[codeField] == code {
		return nil, nil
	}
	taken, err := codeTaken(ctx, tx, code, draft.Record.ID)
	if taken {
		problems.Check(codeField, "is already used by another product")
	}
	return nil, err
}

func payloadOf(verb string, write *record.Write) any {
	announced := map[string]any{nameField: write.Values[nameField]}
	switch verb {
	case "updated":
		return nil
	case "created":
		for _, key := range []string{codeField, priceField, currencyField} {
			announced[key] = write.Values[key]
		}
	}
	return announced
}

func show(ctx context.Context, shown *record.Entity, ids []string) ([]record.Values, error) {
	items, err := records.Details(ctx, shown, ids)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		item[priceField] = lines.Money(amountOf(item[priceField]))
	}
	return items, records.Show(ctx, shown, items)
}

func amountOf(value any) decimal.Decimal {
	switch value := value.(type) {
	case int64:
		return decimal.NewFromInt(value)
	case float64:
		return decimal.NewFromFloat(value)
	}
	return decimal.Zero
}
