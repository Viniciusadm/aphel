package service_catalog

import (
	"context"

	"aphel/contracts/services"
	"aphel/database"
	"aphel/field"
	"aphel/record"
)

const (
	servicesTable = "service_catalog_services"

	requestable = "customer_requestable"
	audience    = "audience"
)

var serviceLabel = field.Localized("Service", "Serviço")

func declared(key, english, portuguese string, kind field.Type) record.Field {
	return record.Field{Key: key, Labels: field.Localized(english, portuguese), Type: kind}
}

func serviceFields() []record.Field {
	name, description := declared("name", "Name", "Nome", field.Text), declared("description", "Description", "Descrição", field.LongText)
	name.Required, name.Searchable, description.Searchable = true, true, true
	priority := record.PriorityField("default_priority", field.Localized("Default priority", "Prioridade padrão"))
	priority.Required = true
	execution := declared("execution_mode", "Execution mode", "Modo de execução", field.Select)
	execution.Required = true
	execution.Options = []field.Choice{
		{Value: services.Manual, Labels: field.Localized("Manual", "Manual"), Color: "#6e7781"},
		{Value: services.Assisted, Labels: field.Localized("Assisted by AI", "Assistido pela IA"), Color: "#1f6feb"},
		{Value: services.Autonomous, Labels: field.Localized("Autonomous AI", "IA autônoma"), Color: "#8250df"},
	}
	served := declared(audience, "Who it is for", "Para quem é", field.Select)
	served.Options = []field.Choice{
		{Value: services.ForCustomers, Labels: field.Localized("Customers", "Clientes"), Color: "#1f6feb"},
		{Value: services.ForStaff, Labels: field.Localized("Internal", "Interno"), Color: "#6e7781"},
		{Value: services.ForBoth, Labels: field.Localized("Customers and internal", "Clientes e interno"), Color: "#1a7f37"},
	}
	return append([]record.Field{
		name, description, declared("team_id", "Responsible team", "Equipe responsável", field.Team), priority, execution, served,
		declared("required_info", "Required information", "Informações necessárias", field.LongText),
		declared("task_templates", "Service tasks", "Tarefas do serviço", field.LongText),
		declared("ai_instructions", "Instructions for the AI", "Instruções para a IA", field.LongText),
		declared(requestable, "Customers can request it in the customer area", "O cliente pode pedir pela área do cliente", field.Checkbox),
	}, record.Timestamps()...)
}

var entity = &record.Entity{
	Type: services.Type, Event: services.Type, Table: servicesTable, Storage: record.Native, Title: "name", ArchivedColumn: "archived_at", Generic: true,
	Read: services.Read, Create: services.Manage, Update: services.Manage, Delete: services.Manage,
	Fields: serviceFields(),
	Traits: record.Flags(record.PrimaryType).With(record.Traits{
		record.PluralLabels: field.Localized("Services", "Serviços"), record.SingularLabels: serviceLabel,
	}),
	FreeText: []string{"description", "ai_instructions", "task_templates"},
}

func fillDefaults(_ context.Context, _ *database.Tx, draft *record.Draft) error {
	for key, usual := range map[string]any{requestable: false, audience: services.ForCustomers} {
		if draft.Values[key] == nil {
			draft.Values[key] = usual
		}
	}
	return nil
}
