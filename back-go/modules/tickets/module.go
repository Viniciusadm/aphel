package tickets

import (
	"slices"

	"aphel/access"
	"aphel/contracts/automation"
	"aphel/contracts/messaging"
	"aphel/contracts/notifications"
	"aphel/contracts/sla"
	"aphel/contracts/telephony"
	"aphel/contracts/tickets"
	"aphel/contracts/workflow"
	"aphel/httpapi"
	"aphel/module"
	"aphel/modules/tickets/boards"
	"aphel/modules/tickets/desk"
	"aphel/modules/tickets/identify"
	"aphel/modules/tickets/parties"
	"aphel/modules/tickets/teach"
	"aphel/modules/tickets/triage"
	"aphel/outbox"
	"aphel/record"
)

var (
	fewestReopenDays, mostReopenDays int64 = 0, 90

	everyone = []string{"admin", "manager", "member"}
	leaders  = []string{"admin", "manager"}
)

var Module = module.Module{
	Key:         tickets.Key,
	Name:        "Tickets",
	Description: "Requests handled by teams: requester, channel, service, responsible team and assignee, priority and stage, sub-tickets between teams that block the parent until they are done",
	Requires:    []string{"workflow", "people", "organizations", "service_catalog", "dependencies"},
	After:       []string{"messaging", "sla", "ai", "assignment"},
	Settings:    settings,
	Tables:      []string{"ticket_transfers", "tickets", "ticket_sequence", "ticket_service_tasks", "ticket_inbound", "ticket_inbound_senders"},
	Migrations: []module.Migration{
		{Version: 1, Description: "create tickets", File: "0001_create_tickets.sql"},
		{Version: 2, Description: "link service tasks to tickets", File: "0002_ticket_service_tasks.sql"},
		{Version: 3, Description: "triage received messages", File: "0003_create_ticket_inbound.sql"},
		{Version: 4, Description: "mark tickets that expect no reply", File: "0004_add_ticket_no_reply.sql"},
		{Version: 5, Description: "requests and internal tickets", File: "0005_ticket_kind.sql"},
		{Version: 6, Description: "teams of tickets before a conversation transfer", File: "0006_ticket_transfers.sql"},
	},
	Permissions: []access.Definition{
		{Permission: tickets.Read, RecordScoped: true, Roles: everyone, Reach: access.Team},
		{Permission: tickets.Create, RecordScoped: true, Roles: everyone, Reach: access.Team},
		{Permission: tickets.Update, RecordScoped: true, Roles: everyone, Reach: access.Team},
		{Permission: tickets.Delete, RecordScoped: true, Roles: leaders},
		{Permission: tickets.Triage, RecordScoped: true, Roles: everyone, Reach: access.Organization},
	},
	Entities:   []*record.Entity{ticketEntity, triage.Entity},
	Routes:     routes,
	Jobs:       triage.Jobs,
	Schedules:  triage.Schedules,
	Consumers:  consumers,
	Extensions: slices.Concat(triage.Extensions(), boards.Extensions(), []any{teach.Task, identify.Task}, contributions, fieldRules, partyTool, agentTools, triggers),
}

var settings = []module.Setting{
	{Key: createFromMessages, Label: "Abrir chamado para mensagens recebidas", Kind: module.Boolean, Default: true,
		Help: "Mensagens de WhatsApp e e-mail que não pertencem a um chamado aberto abrem um chamado novo, vinculado à conversa"},
	{Key: reopenDays, Label: "Dias para reabrir pelo cliente", Kind: module.Number, Default: usualReopenDays, Min: &fewestReopenDays, Max: &mostReopenDays,
		Help: "Se o cliente escrever até esse número de dias depois da resolução, o mesmo chamado é reaberto; depois disso, abre-se um novo"},
	{Key: createFromCalls, Label: "Abrir chamado para ligações recebidas", Kind: module.Boolean, Default: true,
		Help: "Ligações recebidas pela telefonia integrada abrem um chamado para quem ligou; quando a gravação é transcrita, o texto entra no chamado e a IA preenche os campos"},
	{Key: triage.Enabled, Label: "Separar as mensagens recebidas antes de abrir chamado", Kind: module.Boolean, Default: true,
		Help: "Cada mensagem nova passa por um filtro e pela IA: o que é pedido vira chamado; avisos que a equipe precisa acompanhar viram chamado sem resposta; spam, ofertas e mensagens sem relação, e pedidos de quem não tem contato cadastrado, ficam na triagem"},
	{Key: triage.AutomaticSenders, Label: "Remetentes automáticos", Kind: module.LongText, Default: triage.UsualAutomatic,
		Help: "Um início de endereço por linha, como noreply ou nao.responda: a IA lê os e-mails desses endereços para saber se são avisos ou ofertas; na dúvida, abre um chamado sem resposta. Sem IA, são separados como ofertas"},
	{Key: parties.OwnCompany, Label: "Empresa do próprio escritório", Kind: module.Text,
		Help: "Cadastro da própria empresa entre as empresas: o nome dela na mensagem não diz de qual cliente é o pedido"},
	{Key: triage.OfficeAddresses, Label: "E-mails do próprio escritório", Kind: module.LongText,
		Help: "Um por linha: o que a equipe envia desses endereços abre chamado na empresa citada, sem solicitante"},
	{Key: assignmentRule, Label: "Regra de distribuição", Kind: module.Text,
		Help: "Regra que escolhe o responsável dos chamados que chegam sem um, e de novo quando o chamado muda de equipe; sem regra, o chamado fica na fila da equipe"},
}

var consumers = []outbox.Consumer{
	{Name: "tickets.intake", Consume: consumeMessage, Accepts: func(event string) bool { return event == messaging.EventReceived || event == messaging.EventSent }},
	triage.Consumer,
	{Name: "tickets.call_intake", Consume: consumeCall, Accepts: func(event string) bool { return event == telephony.CallLogged || event == telephony.CallTranscribed }},
	{Name: "tickets.service_tasks", Consume: onTicket(reconcileTasks), Accepts: isTicketEvent},
	{Name: "tickets.distribution", Consume: onTicket(distribute), Accepts: isTicketEvent},
	{Name: "tickets.transfers", Consume: onTicket(followTransfer), Accepts: func(event string) bool { return event == messaging.EventTransferred }},
}

var contributions = []any{
	workflow.Source(source), hooks, contextSource, modeSource, fieldScope, senderRules, requests, islands,
	sla.Exemption(func(kind string, values record.Values, metric string) bool {
		return kind == tickets.Ticket && metric == sla.FirstResponse && desk.ExpectsNoReply(values)
	}),
	messaging.ConversationOwner(tickets.Ticket), noticeSource, noticeTexts,
	notifications.Definition{Kind: assigned, PushByDefault: true},
	notifications.Definition{Kind: childResolved, EmailByDefault: true, PushByDefault: true},
}

var triggers = []any{
	automation.OnRecordEvent(tickets.Resolved, "Chamado resolvido", "The ticket entered a done stage", automation.Of(tickets.Ticket)),
	automation.OnRecordEvent(tickets.Canceled, "Chamado cancelado", "The ticket entered a canceled stage", automation.Of(tickets.Ticket)),
	automation.OnRecordEvent(tickets.Reopened, "Chamado reaberto",
		"A done or canceled ticket went back to an open stage, by hand or because the customer wrote again", automation.Of(tickets.Ticket)),
}

func routes(r *httpapi.Group) {
	triage.Mount(r)
	teach.Mount(r)
	identify.Mount(r)
	companyRoutes(r)
}
