package people

import (
	"cmp"
	"context"
	"maps"
	"net/http"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/contracts/people"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/httpapi"
	"aphel/module"
	"aphel/native"
	"aphel/party"
	"aphel/record"
	"aphel/records"
	"aphel/tenant"
)

const (
	companyKind = crm.Company
	mostTargets = 1000

	eventLinked   = "contact.company_linked"
	eventUnlinked = "contact.company_unlinked"
)

type role string

func (role) Choices() []string {
	return []string{"decision_maker", "buyer", "influencer", "user", "other"}
}

type companyName record.Values

func (c companyName) copied() record.Values { return maps.Clone(record.Values(c)) }

func companiesNamed(ctx context.Context, wanted []string) (map[string]companyName, error) {
	ids := slices.Compact(slices.Sorted(slices.Values(wanted)))
	companies := make(map[string]companyName, len(ids))
	if len(ids) == 0 {
		return companies, nil
	}
	owner, enabled, err := module.EnabledEntity(ctx, companyKind)
	if err != nil || !enabled {
		return companies, err
	}
	for batch := range slices.Chunk(ids, mostTargets) {
		labels, err := records.Labels(ctx, companyKind, batch)
		if err != nil || len(labels) == 0 {
			return companies, err
		}
		domains, err := domainsOf(ctx, owner, slices.Collect(maps.Keys(labels)))
		if err != nil {
			return nil, err
		}
		for id, label := range labels {
			named := companyName{"id": id, "name": "", "domain": domains[id]["domain"]}
			if label.Title != nil {
				named["name"] = *label.Title
			}
			if label.Code != nil {
				named["code"] = *label.Code
			}
			companies[id] = named
		}
	}
	return companies, nil
}

func domainsOf(ctx context.Context, owner *record.Entity, ids []string) (map[string]record.Values, error) {
	set, err := fields.Visible(ctx, owner)
	if err != nil || set.Hides("domain") {
		return nil, err
	}
	return records.Columns(ctx, owner, ids, "domain")
}

type linkView struct {
	ID        *string       `json:"link_id"`
	Company   record.Values `json:"company"`
	Role      *role         `json:"role"`
	Primary   bool          `json:"is_primary"`
	CreatedAt *clock.Moment `json:"created_at"`
}

type personView struct {
	ID      *string       `json:"link_id"`
	Contact record.Values `json:"contact"`
	Role    *role         `json:"role"`
	Primary bool          `json:"is_primary"`
}

func (l *link) view(company companyName) linkView {
	shown := company.copied()
	if shown == nil {
		shown = record.Values{"id": l.CompanyID, "name": "", "domain": nil}
	}
	return linkView{l.ID, shown, l.Role, l.Primary, l.CreatedAt}
}

func showNested(ctx context.Context, recordType string, items []record.Values) error {
	owner, err := native.EntityOf(ctx, recordType)
	if err != nil || len(items) == 0 {
		return err
	}
	return records.Show(ctx, owner, items)
}

func companiesOf(ctx context.Context, person string, page httpapi.Page) ([]linkView, int, error) {
	found, err := native.Visible(ctx, kind, person)
	if err != nil {
		return nil, 0, err
	}
	if found == nil {
		return nil, 0, missing()
	}
	if access.Require(ctx, crm.ReadCompanies) != nil {
		return []linkView{}, 0, nil
	}
	links, err := linksOf(ctx, found["id"].(string))
	if err != nil {
		return nil, 0, err
	}
	ids := make([]string, len(links))
	for index := range links {
		ids[index] = links[index].CompanyID
	}
	names, err := companiesNamed(ctx, ids)
	if err != nil {
		return nil, 0, err
	}
	links = slices.DeleteFunc(links, func(known link) bool { return names[known.CompanyID] == nil })
	label := func(known link) string {
		name, _ := names[known.CompanyID]["name"].(string)
		return strings.ToLower(name)
	}
	slices.SortFunc(links, func(left, right link) int {
		if left.Primary != right.Primary {
			return map[bool]int{true: -1, false: 1}[left.Primary]
		}
		return cmp.Or(cmp.Compare(label(left), label(right)), cmp.Compare(left.CompanyID, right.CompanyID))
	})
	from := min(page.Offset(), len(links))
	shown, nested := []linkView{}, []record.Values{}
	for _, known := range links[from:min(from+page.Size, len(links))] {
		view := known.view(names[known.CompanyID])
		shown, nested = append(shown, view), append(nested, view.Company)
	}
	return shown, len(links), showNested(ctx, companyKind, nested)
}

func companyPeople(ctx context.Context, written string, page httpapi.Page) ([]personView, int, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, 0, err
	}
	if err := scope.Require(crm.ReadCompanies); err != nil {
		return nil, 0, err
	}
	company, valid := clock.ParseID(written)
	if visible, err := companyVisible(ctx, company); err != nil {
		return nil, 0, err
	} else if !valid || !visible {
		return nil, 0, fault.New(fault.NotFound, "company_not_found", "company was not found")
	}
	owner, err := native.EntityOf(ctx, kind)
	if err != nil {
		return nil, 0, err
	}
	found, total, err := peopleOf(ctx, owner, scope, company, page)
	if err != nil {
		return nil, 0, err
	}
	shown, nested := make([]personView, len(found)), make([]record.Values, len(found))
	for index := range found {
		one := &found[index]
		nested[index] = record.Values{
			"id": one.id, nameField: one.name, "email": pointed(one.email), "phone": pointed(one.phone), "mobile": pointed(one.mobile), jobField: pointed(one.jobTitle),
		}
		shown[index] = personView{one.link.ID, nested[index], one.link.Role, one.link.Primary}
	}
	return shown, total, showNested(ctx, kind, nested)
}

func pointed(text *string) any {
	if text == nil {
		return nil
	}
	return *text
}

func companyVisible(ctx context.Context, id string) (bool, error) {
	if id == "" || access.Require(ctx, crm.ReadCompanies) != nil {
		return false, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	found, err := fields.Existing(ctx, db, companyKind, []string{id})
	return len(found) > 0, err
}

func linkMissing() error {
	return fault.New(fault.NotFound, "link_not_found", "the contact is not linked to this company")
}

type linkRequest struct {
	CompanyID string `json:"company_id"`
	Role      *role  `json:"role"`
}

func linkCompany(ctx context.Context, written string, request linkRequest) (*linkView, error) {
	owner, err := native.EntityOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	person, err := native.Changeable(ctx, owner, people.Update, written, missing)
	if err != nil {
		return nil, err
	}
	company, valid := clock.ParseID(strings.TrimSpace(request.CompanyID))
	if !valid {
		return nil, fault.Field("invalid link", companyField, "must be a record id")
	}
	if visible, err := companyVisible(ctx, company); err != nil {
		return nil, err
	} else if !visible {
		return nil, fault.Field("invalid link", companyField, field.ReferenceNotFound)
	}
	known, err := findLink(ctx, person.Record.ID, company)
	if err != nil {
		return nil, err
	}
	if known != nil || person.Values[companyField] == company {
		return nil, fault.New(fault.Conflict, "already_linked", "the contact is already linked to this company")
	}
	err = inTransaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := insertLink(ctx, tx, person.Record.ID, company, request.Role); err != nil {
			return err
		}
		return announceLink(ctx, tx, person.Record, eventLinked, company, request.Role)
	})
	if err != nil {
		return nil, err
	}
	if known, err = findLink(ctx, person.Record.ID, company); err != nil || known == nil {
		return nil, cmp.Or(err, linkMissing())
	}
	names, err := companiesNamed(ctx, []string{company})
	view := known.view(names[company])
	return &view, err
}

func unlink(ctx context.Context, written, companyWritten string) error {
	owner, err := native.EntityOf(ctx, kind)
	if err != nil {
		return err
	}
	person, err := native.Changeable(ctx, owner, people.Update, written, missing)
	if err != nil {
		return err
	}
	company, valid := clock.ParseID(companyWritten)
	if !valid {
		return linkMissing()
	}
	known, err := findLink(ctx, person.Record.ID, company)
	if err != nil {
		return err
	}
	if known == nil {
		return linkMissing()
	}
	return inTransaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if removed, err := deleteLink(ctx, tx, person.Record.ID, company); err != nil {
			return err
		} else if !removed {
			return linkMissing()
		}
		return announceLink(ctx, tx, person.Record, eventUnlinked, company, known.Role)
	})
}

func inTransaction(ctx context.Context, work func(context.Context, *database.Tx) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, work)
}

func announceLink(ctx context.Context, tx *database.Tx, person change.Ref, event, company string, chosen *role) error {
	changed := change.Field{Field: "organizations." + company}
	if value := map[string]any{"role": chosen}; event == eventLinked {
		changed.New = value
	} else {
		changed.Old = value
	}
	return change.Record(ctx, tx, change.Mutation{
		Record: &person, Type: event, Payload: map[string]any{companyField: company, "role": chosen}, Changes: []change.Field{changed},
	})
}

type companies struct{}

func (companies) Link(ctx context.Context, person, company string) (bool, error) {
	linked, err := party.CompaniesOf(ctx, person)
	if err != nil || slices.Contains(linked, company) {
		return false, err
	}
	known, err := native.Visible(ctx, kind, person)
	if err != nil {
		return false, err
	}
	if known == nil {
		return false, missing()
	}
	if known[companyField] == nil {
		owner, err := native.EntityOf(ctx, kind)
		if err != nil {
			return false, err
		}
		err = records.Update(ctx, owner, person, &records.Input{Values: record.Values{companyField: company}, Custom: record.Values{}})
		if failure := fault.From(err); err == nil || failure.Kind != fault.Conflict || failure.Details == nil {
			return err == nil, err
		}
	}
	_, err = linkCompany(ctx, person, linkRequest{CompanyID: company})
	return err == nil, err
}

func (companies) Unlink(ctx context.Context, person, company string) (bool, error) {
	known, err := findLink(ctx, person, company)
	if err != nil || known == nil {
		return false, err
	}
	err = unlink(ctx, person, company)
	return err == nil, err
}

func linkRoutes(r *httpapi.Group) {
	r.Get("/people/{contact_id}/organizations", func(w http.ResponseWriter, r *http.Request) error {
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		items, total, err := companiesOf(r.Context(), r.PathValue("contact_id"), page)
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, page, total, items)
	})
	r.Post("/people/{contact_id}/organizations", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[linkRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(linkCompany(r.Context(), r.PathValue("contact_id"), request))
	})
	r.Delete("/people/{contact_id}/organizations/{company_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, unlink(r.Context(), r.PathValue("contact_id"), r.PathValue("company_id")))
	})
	r.Get("/organizations/{company_id}/people", func(w http.ResponseWriter, r *http.Request) error {
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		items, total, err := companyPeople(r.Context(), r.PathValue("company_id"), page)
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, page, total, items)
	})
}
