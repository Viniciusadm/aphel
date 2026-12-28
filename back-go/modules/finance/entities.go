package finance

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/shopspring/decimal"

	"aphel/access"
	"aphel/contracts/crm"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/module"
	"aphel/record"
)

const (
	key = "finance"

	read   access.Permission = "finance.read"
	manage access.Permission = "finance.manage"

	entryType    = "finance.entry"
	accountType  = "finance.account"
	categoryType = "finance.category"
	planType     = "finance.plan"
	paymentType  = "finance.payment"

	entriesTable    = "finance_entries"
	accountsTable   = "finance_accounts"
	categoriesTable = "finance_categories"
	plansTable      = "finance_plans"
	paymentsTable   = "finance_payments"

	incoming  = "in"
	open      = "open"
	partial   = "partial"
	paid      = "paid"
	cancelled = "cancelled"

	nameField   = "name"
	amountField = "amount"
	activeField = "is_active"
)

func plain(key, english, portuguese string, kind field.Type) record.Field {
	return record.Field{Key: key, Labels: field.Localized(english, portuguese), Type: kind}
}

func required(known record.Field) record.Field {
	known.Required = true
	return known
}

func searchable(known record.Field) record.Field {
	known.Searchable = true
	return known
}

func shown(known record.Field) record.Field {
	known.ReadOnly = true
	return known
}

func choice(value, english, portuguese, color string) field.Choice {
	return field.Choice{Value: value, Labels: field.Localized(english, portuguese), Color: color}
}

func choosing(known record.Field, options ...field.Choice) record.Field {
	known.Options = options
	return known
}

func active() record.Field { return plain(activeField, "Active", "Ativa", field.Checkbox) }

func direction() record.Field {
	return required(choosing(plain("direction", "Direction", "Natureza", field.Select), choice(incoming, "Receivable", "A receber", "#1a7f37"), choice("out", "Payable", "A pagar", "#cf222e")))
}

func account() record.Field {
	return record.Lookup("account_id", field.Localized("Account", "Conta"), accountType)
}

func category() record.Field {
	return record.Lookup("category_id", field.Localized("Category", "Categoria"), categoryType)
}

func entity(kind, table string, plural, singular field.Labels, fields ...record.Field) *record.Entity {
	return &record.Entity{
		Type: kind, Event: kind, Table: table, Storage: record.Native, Title: nameField, Generic: true, Read: read, Create: manage, Update: manage, Delete: manage,
		Traits: record.Traits{record.PluralLabels: plural, record.SingularLabels: singular}, Fields: append(fields, record.Timestamps()...),
	}
}

func accounts() *record.Entity {
	return entity(accountType, accountsTable, field.Localized("Accounts", "Contas"), field.Localized("Account", "Conta"),
		required(searchable(plain(nameField, "Name", "Nome", field.Text))),
		choosing(plain("kind", "Kind", "Tipo", field.Select), choice("bank", "Bank", "Banco", ""), choice("cash", "Cash", "Caixa", ""), choice("other", "Other", "Outra", "")),
		plain("details", "Account details", "Dados da conta", field.Text),
		plain("opening_balance", "Opening balance", "Saldo inicial", field.Currency), active(),
	)
}

func categories() *record.Entity {
	return entity(categoryType, categoriesTable, field.Localized("Finance categories", "Categorias financeiras"), field.Localized("Category", "Categoria"),
		required(searchable(plain(nameField, "Name", "Nome", field.Text))), direction(), active(),
	)
}

func plans() *record.Entity {
	return entity(planType, plansTable, field.Localized("Recurring billing", "Cobranças recorrentes"), field.Localized("Recurring billing", "Cobrança recorrente"),
		required(plain(nameField, "Name", "Nome", field.Text)), category(), account(),
		required(plain("amount_field", "Company amount field", "Campo do valor na empresa", field.Text)),
		plain("day_field", "Company due day field", "Campo do dia de vencimento na empresa", field.Text),
		plain("default_day", "Default due day", "Dia de vencimento padrão", field.Number),
		plain("days_ahead", "Days before the due date to create", "Gerar quantos dias antes do vencimento", field.Number), active(),
	)
}

func entries() *record.Entity {
	declared := entity(entryType, entriesTable, field.Localized("Finance entries", "Lançamentos financeiros"), field.Localized("Finance entry", "Lançamento financeiro"),
		required(searchable(plain(nameField, "Description", "Descrição", field.Text))), direction(),
		record.Lookup("company_id", field.Localized("Company", "Empresa"), crm.Company),
		record.Lookup("person_id", field.Localized("Person", "Pessoa"), crm.Contact),
		searchable(plain("counterparty", "Supplier or other", "Fornecedor ou outro", field.Text)), category(), account(),
		required(plain(amountField, "Amount", "Valor", field.Currency)),
		shown(plain("paid_amount", "Paid amount", "Valor pago", field.Currency)),
		required(plain("due_on", "Due on", "Vencimento", field.Date)),
		plain("competence", "Month", "Competência", field.Date),
		shown(choosing(plain("status", "Status", "Situação", field.Select),
			choice(open, "Open", "Em aberto", "#1f6feb"), choice(partial, "Partially paid", "Pago em parte", "#bf8700"),
			choice(paid, "Paid", "Pago", "#1a7f37"), choice(cancelled, "Cancelled", "Cancelado", "#6e7781"))),
		shown(plain("overdue", "Overdue", "Atrasado", field.Checkbox)),
		shown(plain("paid_on", "Paid on", "Pago em", field.Date)),
		plain("document_number", "Document number", "Número do documento", field.Text),
		record.Lookup("plan_id", field.Localized("Recurring billing", "Cobrança recorrente"), planType),
		shown(plain("charge_url", "Payment link", "Link de pagamento", field.URL)),
		shown(plain("charge_code", "Payment code", "Código de pagamento (Pix ou boleto)", field.LongText)),
		plain("notes", "Notes", "Observações", field.LongText),
	)
	declared.Event, declared.FreeText = "finance_entry", []string{"notes"}
	declared.Traits = record.Flags(record.PrimaryType).With(declared.Traits)
	return declared
}

func payments() *record.Entity {
	declared := entity(paymentType, paymentsTable, field.Localized("Payments", "Pagamentos"), field.Localized("Payment", "Pagamento"),
		shown(plain(nameField, "Description", "Descrição", field.Text)),
		shown(record.Lookup("entry_id", field.Localized("Finance entry", "Lançamento financeiro"), entryType)),
		shown(plain(amountField, "Amount", "Valor", field.Currency)),
		shown(plain("paid_on", "Paid on", "Pago em", field.Date)), shown(account()),
		shown(choosing(plain("method", "Method", "Forma", field.Select),
			choice("pix", "Pix", "Pix", ""), choice("boleto", "Bank slip", "Boleto", ""), choice("transfer", "Transfer", "Transferência", ""),
			choice("cash", "Cash", "Caixa", ""), choice("card", "Card", "Cartão", ""), choice("other", "Other", "Outra", ""))),
		shown(plain("notes", "Notes", "Observações", field.Text)),
	)
	declared.Generic, declared.Create, declared.Update, declared.Delete = false, "", "", ""
	return declared
}

var checking = &record.Hooks{Priority: module.UsualPriority, Types: []string{entryType}, Saving: checkEntry}

var usual = map[string]record.Values{
	accountType:  {"kind": "bank", "opening_balance": 0.0, activeField: true},
	categoryType: {activeField: true},
	planType:     {"default_day": float64(usualDay), "days_ahead": float64(usualAhead), activeField: true},
}

var filling = &record.Hooks{Priority: module.UsualPriority, Types: slices.Sorted(maps.Keys(usual)), Saving: fillUsual}

func fillUsual(_ context.Context, _ *database.Tx, draft *record.Draft) error {
	for key, value := range usual[draft.Entity.Type] {
		if draft.Values[key] == nil {
			draft.Values[key] = value
		}
	}
	return nil
}

func invalidEntry(message string) error {
	return fault.New(fault.Validation, "finance_invalid_entry", message)
}

func checkEntry(_ context.Context, _ *database.Tx, draft *record.Draft) error {
	if amount := draft.Values[amountField]; amount != nil {
		if value, err := decimal.NewFromString(fmt.Sprint(amount)); err != nil || !value.IsPositive() {
			return invalidEntry("o valor precisa ser maior que zero")
		}
	}
	if draft.Mode != record.Creating {
		return nil
	}
	named := false
	for _, key := range []string{"company_id", "person_id", "counterparty"} {
		text, _ := draft.Values[key].(string)
		named = named || strings.TrimSpace(text) != ""
	}
	if !named {
		return invalidEntry("informe a empresa, a pessoa ou o fornecedor")
	}
	draft.Values["status"], draft.Values["paid_amount"] = open, 0
	return nil
}
