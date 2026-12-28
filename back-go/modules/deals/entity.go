package deals

import (
	"aphel/access"
	"aphel/contracts/assignment"
	"aphel/contracts/automation"
	"aphel/contracts/crm"
	"aphel/contracts/deals"
	"aphel/contracts/exports"
	"aphel/contracts/imports"
	lines "aphel/contracts/line_items"
	"aphel/contracts/money"
	"aphel/contracts/privacy"
	"aphel/contracts/tagging"
	"aphel/contracts/workflow"
	"aphel/fault"
	"aphel/field"
	"aphel/record"
	"aphel/records"
)

const (
	kind       = deals.RecordType
	dealsTable = "deals"
	invalid    = "invalid deal"
	notMember  = "must be an active member of the organization"

	titleField         = "title"
	amountField        = "amount"
	currencyField      = "currency"
	pipelineField      = "pipeline_id"
	stageField         = "stage_id"
	statusField        = "status"
	probabilityField   = "probability"
	expectedField      = "expected_close_date"
	contactField       = "contact_id"
	companyField       = "company_id"
	ownerField         = "owner_id"
	sourceField        = "source"
	reasonField        = "lost_reason_id"
	noteField          = "lost_reason_note"
	closedField        = "closed_at"
	enteredField       = workflow.EnteredColumn
	activityField      = "last_activity_at"
	recurringField     = "mrr"
	annualField        = "arr"
	contractField      = "tcv"
	contractStartField = "contract_start"
	contractEndField   = "contract_end"
	renewalField       = "renewal_of_deal_id"

	open = "open"
	won  = "won"
	lost = "lost"

	mustBeDate = "must be a date in the YYYY-MM-DD format"
)

func declared(key, english, portuguese string, shape field.Type) record.Field {
	return record.Field{Key: key, Labels: field.Localized(english, portuguese), Type: shape}
}

func dealFields() []record.Field {
	title := declared(titleField, "Title", "Título", field.Text)
	title.Required, title.Searchable = true, true
	status := declared(statusField, "Status", "Situação", field.Select)
	status.Options = []field.Choice{
		{Value: open, Labels: field.Localized("Open", "Em aberto"), Color: "#1f6feb"},
		{Value: won, Labels: field.Localized("Won", "Ganha"), Color: "#1a7f37"},
		{Value: lost, Labels: field.Localized("Lost", "Perdida"), Color: "#cf222e"},
	}
	return append(append([]record.Field{
		declared(recurringField, "MRR", "MRR", field.Currency),
		declared(annualField, "ARR", "ARR", field.Currency),
		declared(contractField, "Total contract value", "Valor total do contrato", field.Currency),
		declared(contractStartField, "Contract start", "Início do contrato", field.Date),
		declared(contractEndField, "Contract end", "Fim do contrato", field.Date),
		title,
		declared(amountField, "Amount", "Valor", field.Currency),
		declared(currencyField, "Currency", "Moeda", field.Text),
		record.Lookup(pipelineField, field.Localized("Pipeline", "Funil"), workflow.Pipelines),
		record.Lookup(stageField, field.Localized("Stage", "Etapa"), workflow.Stages),
		status,
		declared(probabilityField, "Probability (%)", "Probabilidade (%)", field.Number),
		declared(expectedField, "Expected close date", "Previsão de fechamento", field.Date),
		record.Lookup(contactField, field.Localized("Contact", "Contato"), crm.Contact),
		record.Lookup(companyField, field.Localized("Company", "Empresa"), crm.Company),
		declared(ownerField, "Owner", "Responsável", field.User),
		declared(sourceField, "Source", "Origem", field.Text),
		record.Lookup(reasonField, field.Localized("Lost reason", "Motivo da perda"), workflow.LostReason),
		declared(closedField, "Closed at", "Fechada em", field.DateTime),
		declared(enteredField, "Stage entered at", "Entrou na etapa em", field.DateTime),
		declared(activityField, "Last activity", "Última atividade", field.DateTime),
	}, money.BaseFields()...), record.Timestamps()...)
}

func staging(mapping *workflow.Mapping) {
	state, active := statusField, open
	mapping.Rotting, mapping.Probability, mapping.LostReasons = true, true, true
	mapping.StateField, mapping.ActiveState, mapping.CompletedStates = &state, &active, []string{won}
	mapping.RequiredKinds = []workflow.Kind{workflow.Open, workflow.Done, workflow.Canceled}
	mapping.KindLabels = map[workflow.Kind]field.Labels{
		workflow.Done: field.Localized("Won", "Ganho"), workflow.Canceled: field.Localized("Lost", "Perdido"),
	}
	mapping.DefaultStages = []workflow.DefaultStage{
		{Name: field.Localized("Start", "Início"), Kind: workflow.Open, Probability: 10},
		{Name: field.Localized("Review", "Análise"), Kind: workflow.Open, Probability: 25},
		{Name: field.Localized("Preparation", "Preparação"), Kind: workflow.Open, Probability: 50},
		{Name: field.Localized("In progress", "Em andamento"), Kind: workflow.Open, Probability: 75},
		{Name: field.Localized("Won", "Ganho"), Kind: workflow.Done, Probability: 100},
		{Name: field.Localized("Lost", "Perdido"), Kind: workflow.Canceled},
	}
}

func hosting() lines.Mapping {
	amount, rate := amountField, money.RateField
	return lines.Mapping{CurrencyField: currencyField, AmountField: &amount, RateField: &rate}
}

var entity = &record.Entity{
	Type: kind, Event: "deal", Table: dealsTable, Storage: record.Native, Title: titleField,
	OwnerColumn: ownerField, DeletedColumn: "deleted_at", ArchivedColumn: "archived_at",
	Members: &record.Members{Table: "deal_members", RecordColumn: "deal_id", UserColumn: "user_id", RecordKey: "id"},
	Read:    crm.ReadDeals, Create: crm.CreateDeals, Update: crm.UpdateDeals, Delete: crm.DeleteDeals,
	Fields: dealFields(),
	References: []record.Reference{
		{Field: contactField, Target: crm.Contact, OnDelete: record.Clear}, {Field: companyField, Target: crm.Company, OnDelete: record.Clear},
	},
	Relations: []record.Relation{
		record.One("company", field.Localized("Company", "Empresa"), crm.Company, companyField),
		record.One("contact", field.Localized("Contact", "Contato"), crm.Contact, contactField),
		crm.ActivitiesRelation(),
	},
	Traits: record.Flags(
		tagging.Taggable, "scoring.subject", "records.relatable", imports.Importable, exports.Exportable,
		privacy.PersonalData, "notifications.subject", automation.Subject, "validation_rules.subject", record.PrimaryType,
	).With(privacy.RecentBy(activityField)).
		With(privacy.Protects(currencyField, statusField, pipelineField, stageField, enteredField, amountField)).
		With(lines.Host(hosting())).
		With(money.Monetary(money.Mapping{AmountField: amountField, CurrencyField: currencyField, BaseField: money.BaseField, RateField: money.RateField})).
		With(workflow.Stage(staging)).
		With(record.Traits{
			assignment.Workload:   assignment.WorkloadMapping{StateField: statusField, ActiveStates: []string{open}},
			imports.FieldPolicy:   importPolicy,
			record.WebPath:        "deals",
			record.PluralLabels:   field.Localized("Deals", "Oportunidades"),
			record.SingularLabels: field.Localized("Deal", "Oportunidade"),
		}),
	Bulk:         []string{titleField, amountField, currencyField, probabilityField, expectedField, contactField, companyField, ownerField, sourceField},
	Related:      []record.Related{{Column: contactField, Type: crm.Contact}, {Column: companyField, Type: crm.Company}},
	FreeText:     []string{noteField},
	Locked:       []string{titleField, pipelineField, stageField, statusField, currencyField},
	RestoreOrder: 4,
}

var itemTable = record.Addition{
	Type: kind, Module: lines.Key,
	Items: []record.ItemTable{{
		Key: "items", Labels: field.Localized("Items", "Itens"), Table: "line_items", ParentColumn: "record_id",
		Partition: &record.Partition{Column: "record_type", Value: kind},
		Columns: []record.ItemColumn{
			{Column: "total", Labels: field.Localized("Total", "Total")},
			{Column: "quantity", Labels: field.Localized("Quantity", "Quantidade")},
			{Column: "unit_price", Labels: field.Localized("Unit price", "Preço unitário")},
			{Column: "discount_value", Labels: field.Localized("Discount", "Desconto")},
			{Column: "tax_percent", Labels: field.Localized("Tax", "Imposto")},
		},
	}},
}

func missing() error {
	return fault.New(fault.NotFound, "deal_not_found", "deal was not found")
}

func denied(access.Permission) error { return missing() }

var computed = []string{money.BaseField, money.RateField, recurringField, annualField, contractField}

var resolved = append([]string{currencyField, amountField, pipelineField, stageField, statusField, reasonField, closedField}, computed...)

var writing = &records.Kind{
	Invalid:  invalid,
	Stamped:  true,
	Beside:   beside,
	Removed:  auditNote,
	Missing:  missing,
	Denied:   denied,
	Kept:     []string{enteredField, activityField, workflow.DaysInStageField, workflow.IsRottingField},
	Resolved: resolved,
	Computed: append([]string{contractStartField, contractEndField}, computed...),
	Order: []string{
		titleField, currencyField, amountField, probabilityField, expectedField, sourceField, contactField, companyField, ownerField, contractStartField, contractEndField,
	},
	Wording: map[string]string{
		titleField + ": " + field.Required:            titleProblem,
		ownerField + ": must be a user id":            notMember,
		ownerField + ": " + field.ReferenceNotFound:   notMember,
		contactField + ": must be a record id":        field.InvalidReference,
		contactField + ": " + field.ReferenceNotFound: "contact was not found",
		companyField + ": must be a record id":        field.InvalidReference,
		companyField + ": " + field.ReferenceNotFound: "company was not found",
	},
	Parsers: map[string]records.Parser{
		titleField: parseTitle, probabilityField: parseProbability, sourceField: parseSource,
		expectedField: parseDate, contractStartField: parseDate, contractEndField: parseDate,
	},
	Body:     readBody,
	Prepare:  prepare,
	Columns:  columns,
	Storing:  beforeMoving,
	Payload:  payloadOf,
	Announce: announce,
	Show:     show,
}

func init() { entity.Handler = writing }
