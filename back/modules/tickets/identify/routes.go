package identify

import (
	"context"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/crm"
	"aphel/contracts/people"
	"aphel/contracts/tickets"
	"aphel/database"
	"aphel/httpapi"
	"aphel/module"
	"aphel/modules/tickets/desk"
	"aphel/modules/tickets/dialogue"
	"aphel/modules/tickets/triage"
	"aphel/record"
)

const (
	identifier     = "ai_identify"
	codeInvalid    = "ticket_identify_invalid"
	ticketNotFound = "ticket_not_found"
	missing        = "record not found"
)

type subject struct {
	ref        change.Ref
	title      string
	message    string
	sender     string
	senderName string
	contact    record.Values
}

type result struct {
	Contact        string  `json:"contact_id"`
	ContactCreated bool    `json:"contact_created"`
	Company        *string `json:"company_id"`
	CompanyCreated bool    `json:"company_created"`
	Ticket         *string `json:"ticket_id"`
}

func Mount(r *httpapi.Group) {
	r.Post("/tickets/triage/{id}/identify", desk.Answered(conversing(inbound)))
	r.Post("/tickets/triage/{id}/identify/apply", desk.Answered(applyInbound))
	r.Post("/tickets/{id}/identify", desk.Answered(conversing(ticket)))
	r.Post("/tickets/{id}/identify/apply", desk.Answered(applyTicket))
}

func refused(field, problem string) error {
	return desk.Refused(codeInvalid, "invalid contact identification", field, problem)
}

func onBehalf(ctx context.Context, permission access.Permission) (context.Context, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if err := scope.Require(permission); err != nil {
		return nil, err
	}
	var added []access.Definition
	for _, needed := range []access.Permission{crm.ReadContacts, crm.CreateContacts, crm.UpdateContacts, crm.ReadCompanies, crm.CreateCompanies} {
		added = append(added, access.Definition{Permission: needed, RecordScoped: true, Reach: access.Organization})
	}
	return access.With(ctx, scope.Extended(added).ActingAs(identifier, scope.UserID)), nil
}

type finder func(ctx context.Context, id string) (acting context.Context, about *subject, err error)

func inbound(ctx context.Context, id string) (context.Context, *subject, error) {
	acting, err := onBehalf(ctx, tickets.Triage)
	if err != nil {
		return nil, nil, err
	}
	item, err := desk.Named(acting, tickets.Inbound, id, triage.NotFound, missing)
	if err != nil {
		return nil, nil, err
	}
	about := &subject{
		ref: change.Ref{Type: tickets.Inbound, ID: desk.ID(item, "id")}, title: desk.Text(item, "subject"),
		message: triage.FullText(acting, desk.ID(item, "conversation_id"), desk.Text(item, "excerpt")),
		sender:  desk.Text(item, "sender"), senderName: desk.Text(item, "sender_name"),
	}
	if about.contact, err = find(acting, crm.Contact, desk.Text(item, "contact_id")); err != nil {
		return nil, nil, err
	}
	if desk.Text(item, "status") != triage.Awaiting {
		return nil, nil, refused("status", "the message is not waiting for a contact")
	}
	return acting, about, nil
}

func ticket(ctx context.Context, id string) (context.Context, *subject, error) {
	acting, err := onBehalf(ctx, tickets.Update)
	if err != nil {
		return nil, nil, err
	}
	found, err := desk.Named(acting, tickets.Ticket, id, ticketNotFound, missing)
	if err != nil {
		return nil, nil, err
	}
	about := &subject{ref: desk.Ref(desk.ID(found, "id")), title: desk.Text(found, "subject"), message: desk.Text(found, "description")}
	if about.contact, err = find(acting, crm.Contact, desk.Text(found, "requester_id")); err != nil || about.contact == nil {
		return acting, about, err
	}
	about.senderName = fullName(about.contact)
	for _, key := range []string{"phone", "mobile", "email"} {
		if address := desk.Text(about.contact, key); address != "" {
			about.sender = address
		}
	}
	return acting, about, nil
}

func conversing(about finder) func(ctx context.Context, id string, input *dialogue.Input) (*reply, error) {
	return func(ctx context.Context, id string, input *dialogue.Input) (*reply, error) {
		acting, found, err := about(ctx, id)
		if err != nil {
			return nil, err
		}
		return converse(ctx, acting, found, input.Lines)
	}
}

func applyInbound(ctx context.Context, id string, input *proposal) (*result, error) {
	acting, about, err := inbound(ctx, id)
	if err != nil {
		return nil, err
	}
	saved, err := input.save(acting, about)
	if err != nil {
		return nil, err
	}
	var companies []string
	if saved.Company != nil {
		companies = append(companies, *saved.Company)
	}
	for _, other := range input.Others {
		companies = append(companies, other.ID)
	}
	if err := triage.LinkContact(ctx, about.ref.ID, saved.Contact, companies); err != nil {
		return nil, err
	}
	item, err := desk.Load(ctx, tickets.Inbound, about.ref.ID)
	saved.Ticket = desk.Pointer(desk.Text(item, "ticket_id"))
	return saved, err
}

func applyTicket(ctx context.Context, id string, input *proposal) (*result, error) {
	acting, about, err := ticket(ctx, id)
	if err != nil {
		return nil, err
	}
	saved, err := input.save(acting, about)
	if err != nil {
		return nil, err
	}
	changes := record.Values{"requester_id": saved.Contact}
	if saved.Company != nil {
		changes["organization_id"] = *saved.Company
	}
	saved.Ticket = &about.ref.ID
	return saved, desk.Change(ctx, tickets.Ticket, about.ref.ID, changes)
}

func (p *proposal) check(contact record.Values, allowed *creation) error {
	switch {
	case contact != nil:
		return nil
	case allowed.contactsKeptBy != "":
		return refused("contact.existing_id", "contacts come from "+allowed.contactsKeptBy+"; pick a contact already on file")
	case strings.TrimSpace(p.Contact.FirstName+p.Contact.Email+p.Contact.Phone) == "":
		return refused("contact.first_name", "give the contact a name")
	}
	return nil
}

func (p *proposal) save(ctx context.Context, about *subject) (*result, error) {
	allowed, err := creationOf(ctx)
	if err != nil {
		return nil, err
	}
	contact, err := p.settle(ctx, about, allowed)
	if err != nil {
		return nil, err
	}
	if err := p.check(contact, allowed); err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	saved := &result{}
	if err := desk.Saving(ctx, func(ctx context.Context, tx *database.Tx) error {
		return p.write(ctx, tx, scope.UserID, contact, saved)
	}); err != nil {
		return nil, err
	}
	return saved, p.link(ctx, saved)
}

func (p *proposal) write(ctx context.Context, tx *database.Tx, owner string, contact record.Values, saved *result) error {
	*saved = result{}
	switch p.Company.Mode {
	case existing:
		saved.Company = desk.Pointer(p.Company.ID)
	case brandNew:
		id, err := desk.MakeIn(ctx, tx, crm.Company, record.Values{
			"name": strings.TrimSpace(p.Company.Name), "domain": desk.OrNil(p.Company.Domain), "tax_id": desk.OrNil(p.Company.CNPJ),
			"phone": desk.OrNil(p.Company.Phone), "owner_id": owner,
		})
		if err != nil {
			return err
		}
		saved.Company, saved.CompanyCreated = &id, true
	}
	if contact != nil {
		saved.Contact = desk.Text(contact, "id")
		if saved.Company == nil || desk.Text(contact, "company_id") != "" {
			return nil
		}
		return desk.ChangeIn(ctx, tx, crm.Contact, saved.Contact, record.Values{"company_id": *saved.Company})
	}
	values := record.Values{
		"first_name": desk.OrNil(p.Contact.FirstName), "last_name": desk.OrNil(p.Contact.LastName), "email": desk.OrNil(p.Contact.Email),
		"phone": desk.OrNil(p.Contact.Phone), "company_id": nil, "owner_id": owner,
	}
	if saved.Company != nil {
		values["company_id"] = *saved.Company
	}
	id, err := desk.MakeIn(ctx, tx, crm.Contact, values)
	saved.Contact, saved.ContactCreated = id, true
	return err
}

func (p *proposal) link(ctx context.Context, saved *result) error {
	companies, found, err := module.Provider[people.Companies](ctx)
	if err != nil || !found || saved.Company == nil {
		return err
	}
	linked := []string{*saved.Company}
	for _, other := range p.Others {
		linked = append(linked, other.ID)
	}
	for _, company := range linked {
		if _, err := companies.Link(ctx, saved.Contact, company); err != nil {
			return err
		}
	}
	return nil
}
