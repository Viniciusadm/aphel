package tickets

import (
	"context"
	"encoding/json"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/contracts/dependencies"
	"aphel/contracts/notifications"
	"aphel/contracts/tickets"
	"aphel/mail"
	"aphel/modules/tickets/desk"
)

const (
	assigned      = "ticket_assigned"
	childResolved = "subticket_resolved"
)

var (
	noticeSource = &notifications.Source{
		Key: tickets.Key, Intents: intents,
		Accepts: func(event string) bool { return isTicketEvent(event) || event == dependencies.Resolved },
	}
	noticeTexts = &notifications.Texts{Headline: headline}
)

type noticePayload struct {
	ticketEvent
	DependsOn *link `json:"depends_on"`
}

func (p *noticePayload) newOwner() string {
	for _, changed := range p.Changes {
		if changed.Field == owner {
			found, _ := changed.New.(string)
			return found
		}
	}
	return ""
}

func intents(ctx context.Context, circumstances *notifications.Circumstances, event *change.Event) ([]notifications.Intent, error) {
	if event.Record == nil || event.Record.Type != tickets.Ticket {
		return nil, nil
	}
	var happened noticePayload
	if err := json.Unmarshal(event.Payload, &happened); err != nil {
		return nil, err
	}
	summary, err := circumstances.Directory.RecordSummary(ctx, *event.Record)
	if err != nil || summary == nil {
		return nil, err
	}
	notice := notifications.Intent{Kind: assigned, Record: event.Record, Recipient: written(summary.OwnerID)}
	switch event.Type {
	case updated:
		notice.Recipient = happened.newOwner()
	case dependencies.Resolved:
		if happened.DependsOn == nil || happened.DependsOn.Type != tickets.Ticket {
			return nil, nil
		}
		child, valid := clock.ParseID(happened.DependsOn.ID)
		if !valid {
			return nil, nil
		}
		finished, err := circumstances.Directory.RecordSummary(ctx, desk.Ref(child))
		if err != nil {
			return nil, err
		}
		if notice.Kind = childResolved; finished != nil {
			notice.Body = &finished.Title
		}
	}
	if notice.Recipient == "" {
		return nil, nil
	}
	name, err := companyTitle(ctx, circumstances.Directory, notice.Recipient, event.Record.ID)
	if err != nil {
		return nil, err
	}
	if notice.Title = summary.Title; name != nil {
		notice.Title += " — " + *name
	}
	notice.DedupeKey = notifications.EventKey(event, notice.Kind)
	return []notifications.Intent{notice}, nil
}

func companyTitle(ctx context.Context, directory notifications.Directory, recipient, id string) (*string, error) {
	ticket, err := desk.Load(desk.AsSystem(ctx), tickets.Ticket, id)
	if err != nil {
		return nil, err
	}
	chosen := desk.ID(ticket, company)
	if chosen == "" {
		return nil, nil
	}
	return directory.VisibleTitle(ctx, recipient, change.Ref{Type: crm.Company, ID: chosen})
}

func headline(view *notifications.View, actor string, locale mail.Locale) (string, bool) {
	switch view.Kind {
	case assigned:
		return actor + locale.Pick(" atribuiu um chamado a você", " assigned you a ticket"), true
	case childResolved:
		return locale.Pick("Um subchamado de um chamado seu foi concluído", "A sub-ticket of one of your tickets was finished"), true
	}
	return "", false
}
