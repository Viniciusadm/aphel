package tickets

import (
	"context"
	"strings"
	"unicode/utf8"

	"aphel/change"
	"aphel/contracts/agents"
	"aphel/contracts/crm"
	"aphel/contracts/messaging"
	"aphel/contracts/tickets"
	"aphel/fault"
	"aphel/field"
	"aphel/module"
	"aphel/modules/tickets/desk"
	"aphel/payload"
	"aphel/record"
	"aphel/text"
)

const (
	codeNoParty        = "ticket_tool_without_customer"
	codeNotYours       = "ticket_not_found_for_customer"
	codeInvalidTool    = "ticket_tool_invalid_input"
	mostMine           = 10
	longestSubject     = 200
	longestDescription = 4_000
)

var (
	mineOperation   = module.Operation[mineInput, *mineOutput]{Key: "tickets.mine"}
	statusOperation = module.Operation[statusInput, *description]{Key: "tickets.status"}
	openOperation   = module.Operation[openInput, *openedTicket]{Key: "tickets.open"}
)

type mineInput struct {
	_        payload.Strict
	OpenOnly *bool `json:"open_only"`
}

type mineOutput struct {
	Items []description `json:"items"`
}

type statusInput struct {
	_      payload.Strict
	Number uint64 `json:"number"`
}

type openInput struct {
	_           payload.Strict
	Subject     string  `json:"subject"`
	Description *string `json:"description"`
}

type openedTicket struct {
	Number  any    `json:"number"`
	Subject string `json:"subject"`
}

func object(properties map[string]any, required ...string) any {
	shape := map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
	if len(required) > 0 {
		shape["required"] = required
	}
	return shape
}

var (
	anything  = map[string]any{"type": "object"}
	partyTool = []any{
		module.Handle(mineOperation, module.Spec{
			Description: "Tickets of the customer the conversation is with, newest first: { open_only? } -> { items: [{ number, subject, service, stage, situation, priority, created_at, updated_at, resolved_at }] }",
			Labels:      field.Localized("Customer tickets", "Chamados do cliente"), Effect: module.Reads, AI: true, Party: true, Output: anything,
			Input: object(map[string]any{"open_only": map[string]any{"type": "boolean", "description": "Only tickets still open"}}),
		}, mine),
		module.Handle(statusOperation, module.Spec{
			Description: "Where one ticket of the customer stands, by its number: { number } -> { number, subject, service, stage, situation, priority, created_at, updated_at, resolved_at }",
			Labels:      field.Localized("Ticket status", "Situação do chamado"), Effect: module.Reads, AI: true, Party: true, Output: anything,
			Input: object(map[string]any{"number": map[string]any{"type": "integer", "minimum": 1}}, "number"),
		}, status),
		module.Handle(openOperation, module.Spec{
			Description: "Open a ticket for the customer of the conversation and link it to the conversation: { subject, description? } -> { number, subject }",
			Labels:      field.Localized("Open ticket", "Abrir chamado"), Effect: module.Writes, AI: true, Party: true, Output: anything,
			Input: object(map[string]any{
				"subject":     map[string]any{"type": "string", "maxLength": longestSubject, "description": "Short summary of the request"},
				"description": map[string]any{"type": "string", "description": "What the customer asked for, with the details they gave"},
			}, "subject"),
		}, openForParty),
	}
)

func customer(ctx context.Context) (behalf agents.Behalf, field string, err error) {
	behalf, known := agents.CurrentBehalf(ctx)
	switch {
	case !known:
		return behalf, "", fault.New(fault.Forbidden, codeNoParty, "this tool only works in a conversation with an identified customer")
	case behalf.Party.Type == crm.Contact:
		return behalf, person, nil
	case behalf.Party.Type == crm.Company:
		return behalf, company, nil
	}
	return behalf, "", fault.New(fault.Forbidden, codeNoParty, "this tool only works for a person or a company")
}

func mine(ctx context.Context, input mineInput) (*mineOutput, error) {
	behalf, field, err := customer(ctx)
	if err != nil {
		return nil, err
	}
	found, err := newest(ctx, field, behalf.Party.ID, mostMine)
	if err != nil {
		return nil, err
	}
	described, err := describe(ctx, found...)
	output := &mineOutput{Items: []description{}}
	for _, one := range described {
		if input.OpenOnly == nil || !*input.OpenOnly || one.Situation != nil && *one.Situation == "open" {
			output.Items = append(output.Items, one)
		}
	}
	return output, err
}

func status(ctx context.Context, input statusInput) (*description, error) {
	behalf, field, err := customer(ctx)
	if err != nil {
		return nil, err
	}
	id, err := numbered(ctx, int64(input.Number))
	if err != nil {
		return nil, err
	}
	ticket, err := desk.Load(ctx, tickets.Ticket, id)
	if err != nil {
		return nil, err
	}
	if ticket == nil || field == "" || desk.ID(ticket, field) != behalf.Party.ID {
		return nil, desk.Missing(codeNotYours, "this customer has no ticket with that number")
	}
	described, err := describe(ctx, ticket)
	if err != nil {
		return nil, err
	}
	return &described[0], nil
}

func validSubject(code, message, written string) (string, error) {
	subject := strings.TrimSpace(written)
	if subject == "" || utf8.RuneCountInString(subject) > longestSubject {
		return "", desk.Refused(code, message, "subject", "write a short subject")
	}
	return subject, nil
}

func detail(description *string) any {
	return desk.OrNil(text.Cut(written(description), longestDescription))
}

func openForParty(ctx context.Context, input openInput) (*openedTicket, error) {
	behalf, field, err := customer(ctx)
	if err != nil {
		return nil, err
	}
	subject, err := validSubject(codeInvalidTool, "invalid ticket", input.Subject)
	if err != nil {
		return nil, err
	}
	channel, err := channelOf(ctx, behalf.Conversation)
	if err != nil {
		return nil, err
	}
	id, opened, err := openNumbered(ctx, record.Values{"subject": subject, "description": detail(input.Description), "channel": channel, field: behalf.Party.ID})
	if err != nil {
		return nil, err
	}
	return opened, desk.Link(ctx, behalf.Conversation, change.Ref{Type: tickets.Ticket, ID: id})
}

func openNumbered(ctx context.Context, values record.Values) (string, *openedTicket, error) {
	id, err := desk.Make(ctx, tickets.Ticket, values)
	if err != nil {
		return "", nil, err
	}
	ticket, err := desk.Load(ctx, tickets.Ticket, id)
	subject, _ := values["subject"].(string)
	return id, &openedTicket{ticket["number"], subject}, err
}

func channelOf(ctx context.Context, conversation string) (string, error) {
	known, found, err := module.Provider[messaging.Conversations](ctx)
	if err != nil || !found || conversation == "" {
		return desk.OtherOrigin, err
	}
	current, err := known.Conversation(ctx, conversation)
	if err != nil || current == nil {
		return desk.OtherOrigin, err
	}
	return desk.ChannelOf(ctx, current.ChannelKind)
}
