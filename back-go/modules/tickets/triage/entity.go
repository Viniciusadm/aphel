package triage

import (
	"slices"

	"aphel/contracts/ai"
	"aphel/contracts/aifields"
	"aphel/contracts/crm"
	"aphel/contracts/messaging"
	"aphel/contracts/tickets"
	"aphel/field"
	"aphel/modules/tickets/desk"
	"aphel/record"
)

const (
	request   = "request"
	spam      = "spam"
	promotion = "promotion"
	unrelated = "unrelated"
	notice    = "notice"
	internal  = "internal"

	classifying = "classifying"
	resolving   = "resolving"
	Awaiting    = "awaiting_contact"
	notTicket   = "not_ticket"
	converted   = "converted"
	dismissed   = "dismissed"

	blockedSender   = "blocked_sender"
	allowedSender   = "allowed_sender"
	bulkMail        = "bulk_mail"
	automaticSender = "automatic_sender"
	byAI            = "ai"
	withoutAI       = "no_ai"
	timedOut        = "timeout"
	unknownReply    = "unknown_reply"
	byHand          = "manual"

	classifyTask = "tickets.triage_classify"
	threshold    = 80
)

const instructions = "Whether the message asks the team for something. request: someone asks for a service, a document, information or help, reports a problem, or answers about an ongoing matter. internal: nobody expects an answer, but it is about the company that received it and the team has to know or do something: invoices and payment reminders from suppliers it uses, its subscriptions, plans or prices about to change or be renewed, security alerts and account messages, its certificates expiring, changes in the hours or terms of a supplier, announcements. notice: nobody expects an answer either, but it is about one of the customers: results and progress of a customer's filing, a notice from a public body about a customer, a document issued or cancelled for a customer. Automatic messages and no-reply addresses are internal or notice when they are about something the company or its customers have or use. spam: unsolicited or fraudulent messages, phishing, scams. promotion: offers, advertising, newsletters, invitations to events and webinars, sales pitches. unrelated: anything else that needs no action and informs nothing, such as thanks with nothing to do or messages for someone else. When unsure between request and something else, answer request; when unsure between internal and notice, answer notice if a customer is named, otherwise internal; when unsure between these and promotion, answer internal, unless it only sells something."

func fields() []record.Field {
	subject := desk.Searched(desk.Declared("subject", "Subject", "Assunto", field.Text))
	subject.Required = true
	conversation := desk.Declared("conversation_id", "Conversation", "Conversa", field.Text)
	conversation.OwnerManaged, conversation.Writers = true, []string{tickets.Key}
	return append([]record.Field{
		subject,
		desk.Searched(desk.Declared("excerpt", "Excerpt", "Trecho", field.LongText)),
		desk.Searched(desk.Declared("sender", "Sender", "Remetente", field.Text)),
		desk.Searched(desk.Declared("sender_name", "Sender name", "Nome do remetente", field.Text)),
		desk.ChannelField(),
		conversation,
		record.Lookup("contact_id", field.Localized("Contact", "Contato"), crm.Contact),
		desk.Chosen("category", "Category", "Categoria",
			desk.Option(request, "Request", "Chamado"), desk.Option(internal, "Internal", "Interno"),
			desk.Option(notice, "Notice about a customer", "Aviso sobre um cliente"), desk.Option(spam, "Spam", "Spam"),
			desk.Option(promotion, "Promotion", "Oferta ou propaganda"), desk.Option(unrelated, "Unrelated", "Sem relação"),
		),
		desk.Chosen("status", "Triage status", "Situação da triagem",
			desk.Option(classifying, "Classifying", "Classificando"), desk.Option(resolving, "Classifying", "Classificando"),
			desk.Option(Awaiting, "Awaiting contact", "Sem contato cadastrado"), desk.Option(notTicket, "Not a ticket", "Não é chamado"),
			desk.Option(converted, "Converted", "Virou chamado"), desk.Option(dismissed, "Dismissed", "Descartada"),
		),
		desk.Declared("reason", "Reason", "Motivo", field.Text),
		record.Lookup("ticket_id", field.Localized("Ticket", "Chamado"), tickets.Ticket),
	}, record.Timestamps()...)
}

var Entity = &record.Entity{
	Type: tickets.Inbound, Event: "ticket_inbound", Table: "ticket_inbound", Storage: record.Native, Title: "subject", Generic: true, DeletedColumn: "deleted_at",
	Read: tickets.Triage, Create: tickets.Triage, Update: tickets.Triage, Delete: tickets.Triage,
	Fields:  fields(),
	Related: []record.Related{{Column: "contact_id", Type: crm.Contact}},
	Traits: record.Flags(aifields.TrustedCorrections, aifields.FillBlankOnly, aifields.OwnReview, record.TeamAccess).With(record.Traits{
		record.PluralLabels: field.Localized("Received messages", "Mensagens recebidas"), record.SingularLabels: field.Localized("Received message", "Mensagem recebida"),
	}),
	FreeText: []string{"sender_name", "sender", "excerpt"},
}

func Extensions() []any {
	return []any{
		ai.Task{Key: classifyTask, Tier: ai.Fast, LabelPT: "Triagem das mensagens recebidas", LabelEN: "Received message triage"},
		ai.Task{Key: digestTask, Tier: ai.Strong, LabelPT: "Leitura dos anexos dos chamados", LabelEN: "Reading the attachments of tickets"},
		ai.Task{Key: splitTask, Tier: ai.Fast, LabelPT: "Separar os pedidos de uma mensagem", LabelEN: "Splitting a message into requests"},
		aifields.Task{Type: tickets.Inbound, Task: classifyTask},
		aifields.Default{Type: tickets.Inbound, Field: "category", Kind: aifields.Classify, Threshold: threshold, Instructions: instructions},
		messaging.BlockedSenders(SenderRules),
		messaging.SilentConversations(silent),
	}
}

func rejectable(category string) bool {
	return slices.Contains([]string{spam, promotion, unrelated}, category)
}
