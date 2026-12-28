package tickets

const (
	Key      = "tickets"
	Ticket   = "tickets.ticket"
	Read     = "tickets.read"
	Create   = "tickets.create"
	Update   = "tickets.update"
	Delete   = "tickets.delete"
	Inbound  = "tickets.inbound"
	Triage   = "tickets.triage"
	Internal = "internal"
	Request  = "request"

	Resolved = "ticket.resolved"
	Canceled = "ticket.canceled"
	Reopened = "ticket.reopened"
)

var Channels = []string{"whatsapp", "email", "phone", "web", "internal", "other"}
