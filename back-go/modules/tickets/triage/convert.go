package triage

import (
	"cmp"
	"context"
	"fmt"
	"strings"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/contracts/tickets"
	"aphel/modules/tickets/desk"
	"aphel/modules/tickets/parties"
	"aphel/record"
	"aphel/text"
)

const shortestPhone = 10

func companyFor(ctx context.Context, item record.Values, about *message, contact string, companies []string) (*parties.Choice, []parties.Company, error) {
	decided, err := parties.Load(ctx, companies)
	if err != nil {
		return nil, nil, err
	}
	if len(decided) == 1 {
		return &parties.Choice{Company: decided[0].ID}, nil, nil
	}
	if len(decided) > 1 {
		return &parties.Choice{Company: decided[0].ID}, decided, nil
	}
	choice, err := parties.Choose(ctx, &parties.Source{
		Contact: contact, Subject: about.subject, Message: about.body + "\n" + strings.Join(about.attached.names, "\n"),
		SenderName: desk.Text(item, "sender_name"), Conversation: about.conversation,
	})
	if err != nil || choice.Company != "" {
		return choice, nil, err
	}
	return choice, choice.Options, nil
}

func convert(ctx context.Context, item record.Values, contact string, companies []string) (string, error) {
	about := messageOf(ctx, item)
	choice, open, err := companyFor(ctx, item, about, contact, companies)
	if err != nil {
		return "", err
	}
	parts := split(ctx, desk.Text(item, "id"), about, open)
	opened, err := openParts(ctx, item, about, contact, choice.Company, parts)
	if err != nil {
		return "", err
	}
	if err := about.digest(ctx, opened...); err != nil {
		return "", err
	}
	if id, valid := clock.ParseID(contact); valid {
		if err := desk.Link(ctx, about.conversation, change.Ref{Type: crm.Contact, ID: id}); err != nil {
			return "", err
		}
	}
	return opened[0], nil
}

func openParts(ctx context.Context, item record.Values, about *message, contact, company string, parts []part) ([]string, error) {
	usual := desk.Opening{
		Conversation: about.conversation, Subject: about.subject, Description: about.withFiles(), Channel: about.channel,
		Requester: contact, Company: company, Undecided: true,
	}
	if contact == "" {
		usual.Sender = senderOf(item)
	}
	openings := []desk.Opening{usual}
	switch {
	case len(parts) == 1:
		openings[0].Service, openings[0].Company = parts[0].Service, cmp.Or(company, parts[0].Company)
	case len(parts) > 1:
		openings = openings[:0]
		for index, asked := range parts {
			opening := usual
			opening.Subject, opening.Service, opening.Company = asked.Subject, asked.Service, cmp.Or(asked.Company, company)
			opening.Description = fmt.Sprintf("Pedido %d de %d do e-mail \"%s\": %s\n\n%s", index+1, len(parts), about.subject, asked.Summary, usual.Description)
			openings = append(openings, opening)
		}
	}
	opened := make([]string, len(openings))
	for index := range openings {
		id, err := desk.Open(ctx, &openings[index])
		if err != nil {
			return nil, err
		}
		opened[index] = id
	}
	return opened, nil
}

func LinkContact(ctx context.Context, id, contact string, companies []string) error {
	item, err := desk.Load(ctx, tickets.Inbound, id)
	if err != nil || item == nil || desk.Text(item, "status") != Awaiting {
		return err
	}
	ticket, err := convert(ctx, item, contact, companies)
	if err != nil {
		return err
	}
	return save(ctx, id, record.Values{"contact_id": contact, "status": converted, "ticket_id": desk.OrNil(ticket)})
}

func addressesOf(contact record.Values) []string {
	var known []string
	for _, key := range []string{"email", "phone", "mobile"} {
		if address := desk.Text(contact, key); address != "" {
			known = append(known, strings.ToLower(address))
		}
	}
	for _, address := range known {
		if digits := text.Digits(address); len(digits) >= shortestPhone {
			known = append(known, digits, "+"+digits, "+55"+digits, "55"+digits)
		}
	}
	return known
}

func releaseFor(ctx context.Context, id string) error {
	contact, err := desk.Load(ctx, crm.Contact, id)
	if err != nil || contact == nil {
		return err
	}
	waiting, err := awaitingFrom(ctx, addressesOf(contact))
	if err != nil {
		return err
	}
	for _, item := range waiting {
		if err := LinkContact(ctx, item, id, nil); err != nil {
			return err
		}
	}
	return nil
}
