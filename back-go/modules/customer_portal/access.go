package customer_portal

import (
	"context"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/organizations"
	"aphel/contracts/people"
	"aphel/contracts/portal"
	"aphel/contracts/site"
	"aphel/database"
	"aphel/fault"
	parties "aphel/party"
	"aphel/tenant"
)

const (
	codeNotFound  = "customer_portal_access_not_found"
	codeExists    = "customer_portal_access_exists"
	codeNotLinked = "customer_portal_not_linked"
	codeNoEmail   = "customer_portal_person_without_email"
	codeRole      = "customer_portal_invalid_role"
	codeNotSent   = "customer_portal_invite_not_sent"

	mostLinked = 100
)

func (g *grant) shown(person, company party) shownAccess {
	answer := shownAccess{
		ID: g.ID, Person: person, Company: company, Role: g.Role,
		CreatedAt: clock.Offset(g.CreatedAt), UpdatedAt: clock.Offset(g.UpdatedAt),
	}
	if g.InvitedAt != nil {
		invited := clock.Offset(*g.InvitedAt)
		answer.InvitedAt = &invited
	}
	return answer
}

func (g *grant) announce(ctx context.Context, tx *database.Tx, event string, changes ...change.Field) error {
	return change.Record(ctx, tx, change.Mutation{
		Record: &change.Ref{Type: organizations.Record, ID: g.CompanyID}, Type: event, Changes: changes,
		Payload: map[string]any{"access_id": g.ID, "person_id": g.PersonID, "company_id": g.CompanyID, "role": g.Role},
	})
}

func inTransaction(ctx context.Context, work func(context.Context, *database.Tx) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, work)
}

func checkRole(ctx context.Context, role string) (string, error) {
	known, err := roles(ctx)
	if err != nil {
		return "", err
	}
	role = strings.TrimSpace(role)
	if !slices.ContainsFunc(known, func(declared portal.Role) bool { return declared.Key == role }) {
		failure := fault.Field("papel desconhecido", "role", "escolha um dos papéis da área do cliente")
		failure.Code = codeRole
		return "", failure
	}
	return role, nil
}

func authorOf(ctx context.Context) (*string, error) {
	scope, err := access.From(ctx)
	if err != nil || scope.IsSystem() {
		return nil, err
	}
	return &scope.UserID, nil
}

func give(ctx context.Context, person, company, role string) (*grant, error) {
	if err := access.Require(ctx, canManage); err != nil {
		return nil, err
	}
	role, err := checkRole(ctx, role)
	if err != nil {
		return nil, err
	}
	if _, err := findParty(ctx, people.Record, person); err != nil {
		return nil, err
	}
	if _, err := findParty(ctx, organizations.Record, company); err != nil {
		return nil, err
	}
	linked, err := parties.CompaniesOf(ctx, person)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(linked, company) {
		return nil, fault.New(fault.Validation, codeNotLinked, "a pessoa não está vinculada a esta empresa; vincule-a primeiro")
	}
	existing, err := findPair(ctx, person, company)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return nil, fault.New(fault.Conflict, codeExists, "esta pessoa já tem acesso a esta empresa na área do cliente")
	}
	return insertGrant(ctx, person, company, role)
}

func insertGrant(ctx context.Context, person, company, role string) (*grant, error) {
	author, err := authorOf(ctx)
	if err != nil {
		return nil, err
	}
	now := clock.Now()
	row := &grant{ID: clock.NewID(), PersonID: person, CompanyID: company, Role: role, CreatedBy: author, CreatedAt: now, UpdatedAt: now}
	return row, inTransaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := grants.Insert(ctx, tx, row); err != nil {
			return err
		}
		return row.announce(ctx, tx, eventGranted, change.Field{Field: "person_id", New: person}, change.Field{Field: "role", New: role})
	})
}

func existingGrant(ctx context.Context, id string) (*grant, error) {
	missing := fault.New(fault.NotFound, codeNotFound, "acesso à área do cliente não encontrado")
	id, valid := clock.ParseID(id)
	if !valid {
		return nil, missing
	}
	row, err := findGrant(ctx, id)
	if err == nil && row == nil {
		return nil, missing
	}
	return row, err
}

func changeRole(ctx context.Context, id, role string) (*grant, error) {
	if err := access.Require(ctx, canManage); err != nil {
		return nil, err
	}
	role, err := checkRole(ctx, role)
	if err != nil {
		return nil, err
	}
	row, err := existingGrant(ctx, id)
	if err != nil {
		return nil, err
	}
	if _, err := findParty(ctx, organizations.Record, row.CompanyID); err != nil || row.Role == role {
		return row, err
	}
	previous := row.Role
	row.Role, row.UpdatedAt = role, clock.Now()
	return row, inTransaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := grants.Update(ctx, tx, row); err != nil {
			return err
		}
		return row.announce(ctx, tx, eventChanged, change.Field{Field: "role", Old: previous, New: role})
	})
}

func revoke(ctx context.Context, id string) error {
	if err := access.Require(ctx, canManage); err != nil {
		return err
	}
	row, err := existingGrant(ctx, id)
	if err != nil {
		return err
	}
	if _, err := findParty(ctx, organizations.Record, row.CompanyID); err != nil {
		return err
	}
	return inTransaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := grants.Delete(ctx, tx, row); err != nil {
			return err
		}
		return row.announce(ctx, tx, eventRevoked, change.Field{Field: "role", Old: row.Role})
	})
}

func inviteAgain(ctx context.Context, id string) (*grant, error) {
	if err := access.Require(ctx, canManage); err != nil {
		return nil, err
	}
	row, err := existingGrant(ctx, id)
	if err != nil {
		return nil, err
	}
	return row, row.invite(ctx)
}

func (g *grant) invite(ctx context.Context) error {
	person, err := findParty(ctx, people.Record, g.PersonID)
	if err != nil {
		return err
	}
	company, err := findParty(ctx, organizations.Record, g.CompanyID)
	if err != nil {
		return err
	}
	if person.Email == nil {
		return fault.New(fault.Validation, codeNoEmail, "a pessoa não tem e-mail; cadastre o e-mail para convidá-la")
	}
	name := person.Name
	if name == "" {
		name = *person.Email
	}
	message := "Acesso de " + person.Name + " à área do cliente de " + company.Name + "."
	service := access.With(ctx, access.System().ActingAs(portal.Key, "invitations"))
	answer, err := site.InviteCustomer.Call(service, site.Invitation{Email: *person.Email, Name: name, PersonID: &person.ID, Message: &message})
	if err != nil {
		return err
	}
	if !answer.Sent {
		return fault.New(fault.Unavailable, codeNotSent, "o convite não pôde ser enviado; confira o envio de e-mail (SMTP) nas configurações")
	}
	now := clock.Now()
	g.InvitedAt = &now
	return markInvited(ctx, g.ID, now)
}

type linkedCompany struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	HasAccess bool   `json:"has_access"`
}

func linkedCompanies(ctx context.Context, person string) ([]linkedCompany, error) {
	if _, err := findParty(ctx, people.Record, person); err != nil {
		return nil, err
	}
	granted, err := grantsOfPerson(ctx, person)
	if err != nil {
		return nil, err
	}
	linked, err := parties.CompaniesOf(ctx, person)
	if err != nil {
		return nil, err
	}
	slices.Sort(linked)
	linked = linked[:min(len(linked), mostLinked)]
	known := partiesOf(ctx, organizations.Record, linked)
	found := []linkedCompany{}
	for _, id := range linked {
		if company, ok := known[id]; ok {
			reached := slices.ContainsFunc(granted, func(row grant) bool { return row.CompanyID == id })
			found = append(found, linkedCompany{id, company.Name, reached})
		}
	}
	slices.SortStableFunc(found, func(left, right linkedCompany) int { return strings.Compare(left.Name, right.Name) })
	return found, nil
}
