package tickets

import (
	"aphel/contracts/assignment"
	"aphel/contracts/automation"
	"aphel/contracts/crm"
	"aphel/contracts/exports"
	"aphel/contracts/imports"
	"aphel/contracts/services"
	"aphel/contracts/tagging"
	"aphel/contracts/tickets"
	"aphel/contracts/workflow"
	"aphel/field"
	"aphel/modules/tickets/desk"
	"aphel/record"
	"aphel/staged"
)

const (
	table    = "tickets"
	created  = "ticket.created"
	updated  = "ticket.updated"
	owner    = "owner_id"
	team     = "team_id"
	service  = "service_id"
	parent   = "parent_id"
	person   = "requester_id"
	company  = "organization_id"
	resolved = "resolved_at"
	closed   = "closed_at"
)

func managed(key, english, portuguese string, kind field.Type) record.Field {
	declared := desk.Declared(key, english, portuguese, kind)
	declared.OwnerManaged = true
	return declared
}

func ticketFields() []record.Field {
	subject := desk.Searched(desk.Declared("subject", "Subject", "Assunto", field.Text))
	subject.Required = true
	root := record.Lookup("root_id", field.Localized("Root ticket", "Chamado de origem"), tickets.Ticket)
	root.OwnerManaged = true
	request, internal := desk.Option(tickets.Request, "From a customer", "De cliente"), desk.Option(tickets.Internal, "Internal", "Interno")
	request.Color, internal.Color = "#1f6feb", "#6e7781"
	return append([]record.Field{
		desk.Searched(managed("number", "Number", "Número", field.Number)),
		subject,
		desk.Searched(desk.Declared("description", "Description", "Descrição", field.LongText)),
		record.Lookup(person, field.Localized("Requester", "Solicitante"), crm.Contact),
		record.Lookup(company, field.Localized("Organization", "Empresa"), crm.Company),
		desk.ChannelField(),
		desk.Chosen("kind", "Kind", "Tipo", request, internal),
		desk.Searched(desk.Declared("sender", "Sent by", "Enviado por", field.Text)),
		desk.Declared(desk.NoReply, "Notice, no reply", "Aviso, sem resposta", field.Checkbox),
		record.Lookup(service, field.Localized("Service", "Serviço"), services.Type),
		desk.Declared(team, "Responsible team", "Equipe responsável", field.Team),
		desk.Declared(owner, "Assignee", "Responsável", field.User),
		record.PriorityField("priority", field.Localized("Priority", "Prioridade")),
		record.Lookup("pipeline_id", field.Localized("Pipeline", "Fluxo"), workflow.Pipelines),
		record.Lookup("stage_id", field.Localized("Stage", "Situação"), workflow.Stages),
		managed("stage_entered_at", "In stage since", "Na situação desde", field.DateTime),
		record.Lookup(parent, field.Localized("Parent ticket", "Chamado principal"), tickets.Ticket),
		root,
		managed("first_response_at", "First response at", "Primeira resposta em", field.DateTime),
		managed(resolved, "Resolved at", "Resolvido em", field.DateTime),
		managed(closed, "Closed at", "Encerrado em", field.DateTime),
		managed("reopened_count", "Times reopened", "Reaberturas", field.Number),
		managed("created_by", "Created by", "Aberto por", field.User),
	}, record.Timestamps()...)
}

func stages(mapping *workflow.Mapping) {
	stage := func(kind workflow.Kind, english, portuguese string) workflow.DefaultStage {
		return workflow.DefaultStage{Kind: kind, Name: field.Localized(english, portuguese)}
	}
	mapping.RequiredKinds, mapping.CompletionByTeam = []workflow.Kind{workflow.Open, workflow.Done, workflow.Canceled}, true
	mapping.DefaultStages = []workflow.DefaultStage{
		stage(workflow.Open, "New", "Novo"), stage(workflow.Open, "In progress", "Em atendimento"),
		stage(workflow.Open, "Waiting for requester", "Aguardando solicitante"), stage(workflow.Open, "Waiting for another team", "Aguardando outro setor"),
		stage(workflow.Done, "Resolved", "Resolvido"), stage(workflow.Canceled, "Canceled", "Cancelado"),
	}
	mapping.KindLabels = map[workflow.Kind]field.Labels{
		workflow.Done: field.Localized("Resolved", "Resolvido"), workflow.Canceled: field.Localized("Canceled", "Cancelado"),
	}
}

var (
	source = staged.Table{Kind: tickets.Ticket}

	ticketEntity = &record.Entity{
		Type: tickets.Ticket, Event: "ticket", Table: table, Storage: record.Native, Title: "subject", Generic: true,
		OwnerColumn: owner, TeamColumn: team, DeletedColumn: "deleted_at", ArchivedColumn: "archived_at",
		Read: tickets.Read, Create: tickets.Create, Update: tickets.Update, Delete: tickets.Delete,
		Fields: ticketFields(),
		Relations: []record.Relation{
			record.Many("subtickets", field.Localized("Subtickets", "Subchamados"), tickets.Ticket, parent),
			record.One("requester", field.Localized("Requester", "Solicitante"), crm.Contact, person),
			record.One("organization", field.Localized("Organization", "Empresa"), crm.Company, company),
		},
		Related: []record.Related{{Column: person, Type: crm.Contact}, {Column: company, Type: crm.Company}},
		Traits: record.Flags(
			tagging.Taggable, "records.relatable", imports.Importable, exports.Exportable, "notifications.subject", automation.Subject, "validation_rules.subject",
			record.PrimaryType, record.OwnerAssignedLater, record.TeamAccess,
		).With(workflow.Stage(stages)).With(record.Traits{
			assignment.OpenWhileEmpty: []string{resolved, closed},
			record.WebPath:            "tickets",
			record.PluralLabels:       field.Localized("Tickets", "Chamados"),
			record.SingularLabels:     field.Localized("Ticket", "Chamado"),
		}),
		FreeText: []string{"description"},
	}
)
