package tickets

import (
	"context"
	"slices"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/agents"
	"aphel/contracts/people"
	"aphel/contracts/tickets"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/module"
	"aphel/modules/tickets/desk"
	"aphel/modules/tickets/parties"
	directory "aphel/party"
	"aphel/record"
	"aphel/records"
)

const (
	codeNothingToLink = "ticket_nothing_to_link"
	linker            = "tickets_companies"
)

var remoteChannels = []string{"email", "whatsapp", "telegram"}

type companyChoices struct {
	Options []parties.Company `json:"options"`
	Belongs bool              `json:"requester_belongs"`
}

func companyRoutes(r *httpapi.Group) {
	r.Get("/tickets/{id}/companies", desk.Shown(companies))
	r.Post("/tickets/{id}/link-requester", desk.Shown(linkRequester))
}

func requesterBelongs(ctx context.Context, ticket record.Values) (bool, error) {
	requester, chosen := desk.ID(ticket, person), desk.ID(ticket, company)
	if requester == "" {
		return chosen == "" || !slices.Contains(remoteChannels, desk.Text(ticket, "channel")), nil
	}
	own, err := directory.CompaniesOf(ctx, requester)
	if chosen == "" {
		return len(own) < 2, err
	}
	return slices.Contains(own, chosen), err
}

func accessible(ctx context.Context, written string, permission access.Permission, need records.Need) (change.Ref, record.Values, error) {
	if err := access.Require(ctx, permission); err != nil {
		return change.Ref{}, nil, err
	}
	subject, err := records.Accessible(ctx, tickets.Ticket, written, need)
	if err != nil {
		return subject, nil, err
	}
	ticket, err := desk.Named(ctx, tickets.Ticket, subject.ID, "ticket_not_found", "ticket not found")
	return subject, ticket, err
}

func companies(ctx context.Context, id string) (*companyChoices, error) {
	_, ticket, err := accessible(ctx, id, tickets.Read, records.Reading)
	if err != nil {
		return nil, err
	}
	choices := &companyChoices{Options: []parties.Company{}}
	if desk.ID(ticket, company) == "" {
		named, err := new(parties.Registered).Mentioned(ctx, desk.Text(ticket, "subject")+"\n"+desk.Text(ticket, "description"))
		if err != nil {
			return nil, err
		}
		choices.Options = append(choices.Options, named...)
	}
	own, err := parties.Own(ctx, desk.ID(ticket, person))
	if err != nil {
		return nil, err
	}
	for _, known := range own {
		if !slices.Contains(choices.Options, known) {
			choices.Options = append(choices.Options, known)
		}
	}
	choices.Belongs, err = requesterBelongs(ctx, ticket)
	return choices, err
}

func linkRequester(ctx context.Context, id string) (*companyChoices, error) {
	subject, ticket, err := accessible(ctx, id, tickets.Update, records.Updating)
	if err != nil {
		return nil, err
	}
	links, found, err := module.Provider[people.Companies](ctx)
	if err != nil {
		return nil, err
	}
	requester, chosen := desk.ID(ticket, person), desk.ID(ticket, company)
	if requester == "" || chosen == "" || !found {
		return nil, fault.New(fault.Validation, codeNothingToLink, "the ticket needs a requester and a company")
	}
	acting, err := desk.ActingFor(ctx, linker)
	if err != nil {
		return nil, err
	}
	if _, err := links.Link(acting, requester, chosen); err != nil {
		return nil, err
	}
	if err := desk.Saving(ctx, func(ctx context.Context, tx *database.Tx) error {
		return change.Publish(ctx, tx, change.Mutation{Type: agents.ResumeRequested, Record: &subject})
	}); err != nil {
		return nil, err
	}
	return companies(ctx, id)
}
