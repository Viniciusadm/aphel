package triage

import (
	"cmp"
	"context"

	"aphel/contracts/tickets"
	"aphel/modules/tickets/desk"
	"aphel/modules/tickets/parties"
	"aphel/record"
)

type about int

const (
	theCompany about = iota
	aCustomer
	unsure
)

func save(ctx context.Context, id string, values record.Values) error {
	return desk.Change(ctx, tickets.Inbound, id, values)
}

func resolve(ctx context.Context, id, reason string) error {
	if claimed, err := claim(ctx, id); err != nil || !claimed {
		return err
	}
	failure := conclude(ctx, id, reason)
	if failure != nil {
		if err := release(ctx, id); err != nil {
			return err
		}
	}
	return failure
}

func reasonFor(stored, reason string, decided bool) string {
	switch stored {
	case unknownReply:
		stored = ""
	case bulkMail, automaticSender:
		if reason != "" && decided {
			stored = ""
		}
	}
	return cmp.Or(stored, reason, byAI)
}

func usualCategory(stored string) string {
	switch stored {
	case bulkMail:
		return promotion
	case automaticSender:
		return internal
	}
	return request
}

func conclude(ctx context.Context, id, reason string) error {
	item, err := desk.Load(ctx, tickets.Inbound, id)
	if err != nil || item == nil {
		return err
	}
	decided, stored := desk.Text(item, "category"), desk.Text(item, "reason")
	if stored == unknownReply && decided == "" {
		return save(ctx, id, record.Values{"status": notTicket, "reason": unknownReply})
	}
	category := cmp.Or(decided, usualCategory(stored))
	reason = reasonFor(stored, reason, decided != "")
	switch {
	case category == notice || category == internal:
		subject := aCustomer
		if decided == "" {
			subject = unsure
		} else if category == internal {
			subject = theCompany
		}
		return openNotice(ctx, id, item, reason, subject)
	case category != request:
		return save(ctx, id, record.Values{"status": notTicket, "category": category, "reason": reason})
	}
	contact, office, err := contactOf(ctx, item)
	if err != nil {
		return err
	}
	if contact == "" && !office {
		return save(ctx, id, record.Values{"status": Awaiting, "reason": reason})
	}
	ticket, err := convert(ctx, item, contact, nil)
	if err != nil {
		return err
	}
	return save(ctx, id, record.Values{"status": converted, "category": request, "reason": reason, "ticket_id": desk.OrNil(ticket)})
}

func contactOf(ctx context.Context, item record.Values) (contact string, office bool, err error) {
	if office, err = fromTheOffice(ctx, desk.Text(item, "sender")); err != nil || office {
		return "", office, err
	}
	return desk.Text(item, "contact_id"), false, nil
}

func senderOf(item record.Values) string {
	address, name := desk.Text(item, "sender"), desk.Text(item, "sender_name")
	if address == "" || name == "" || name == address {
		return address
	}
	return name + " <" + address + ">"
}

func openNotice(ctx context.Context, id string, item record.Values, reason string, subject about) error {
	message := messageOf(ctx, item)
	contact, _, err := contactOf(ctx, item)
	if err != nil {
		return err
	}
	company := ""
	if subject != theCompany {
		choice, err := parties.Choose(ctx, &parties.Source{
			Contact: contact, Subject: message.subject, Message: message.body, SenderName: desk.Text(item, "sender_name"), Conversation: message.conversation,
		})
		if err != nil {
			return err
		}
		company = choice.Company
	}
	category := notice
	if subject == theCompany || subject == unsure && company == "" {
		category, contact = internal, ""
	}
	ticket, err := desk.Open(ctx, &desk.Opening{
		Conversation: message.conversation, Subject: message.subject, Description: message.withFiles(), Channel: message.channel, Requester: contact,
		NoReply: true, Internal: category == internal, Company: company, Undecided: true, Sender: senderOf(item),
	})
	if err != nil {
		return err
	}
	if err := message.digest(ctx, ticket); err != nil {
		return err
	}
	return save(ctx, id, record.Values{"status": converted, "category": category, "reason": reason, "ticket_id": ticket})
}
