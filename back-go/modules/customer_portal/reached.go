package customer_portal

import (
	"context"
	"slices"
	"strings"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/portal"
	"aphel/contracts/site"
	"aphel/fault"
	"aphel/module"
	"aphel/payload"
	"aphel/records"
)

const codeNoAccess = "customer_portal_no_access"

type reachRequest struct {
	Person   *string `json:"person_id"`
	Customer *string `json:"customer_id"`
	Company  string  `json:"company_id"`
}

type reach struct {
	Role     string   `json:"role"`
	Sections []string `json:"sections"`
	Slots    []string `json:"slots"`
	Person   string   `json:"person_id"`
}

func personOfCustomer(ctx context.Context, customer string) (string, error) {
	id, valid := clock.ParseID(customer)
	if !valid {
		return "", nil
	}
	ctx = access.With(ctx, access.System())
	entity, enabled, err := module.EnabledEntity(ctx, site.CustomerType)
	if err != nil || !enabled {
		return "", err
	}
	values, err := records.Load(ctx, entity, id)
	if err != nil && !records.IsMissing(entity, err) {
		return "", err
	}
	person, _ := clock.ParseID(written(values, "person_id"))
	return person, nil
}

func (r *reachRequest) person(ctx context.Context) (string, error) {
	switch {
	case r.Person != nil && strings.TrimSpace(*r.Person) != "":
		person, _ := clock.ParseID(*r.Person)
		return person, nil
	case r.Customer != nil:
		return personOfCustomer(ctx, *r.Customer)
	}
	return "", nil
}

func reached(ctx context.Context, input portal.AccessRequest) (portal.AccessAnswer, error) {
	var request reachRequest
	if err := payload.Decode(input, &request); err != nil {
		return nil, fault.New(fault.Validation, "", "invalid operation input: "+err.Error())
	}
	denied := fault.New(fault.Forbidden, codeNoAccess, "no access to this company")
	person, err := request.person(ctx)
	if err != nil {
		return nil, err
	}
	company, valid := clock.ParseID(request.Company)
	if person == "" || !valid {
		return nil, denied
	}
	row, err := findPair(ctx, person, company)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, denied
	}
	known, err := entries(ctx)
	if err != nil {
		return nil, err
	}
	answer := reach{Role: row.Role, Sections: []string{}, Slots: []string{}, Person: person}
	for _, section := range visibleTo(row.Role, known) {
		answer.Sections = append(answer.Sections, section.Key)
		answer.Slots = append(answer.Slots, section.slots...)
	}
	slices.Sort(answer.Slots)
	answer.Slots = slices.Compact(answer.Slots)
	return answer, nil
}
