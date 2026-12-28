package people

import (
	"context"
	"slices"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/ai"
	"aphel/contracts/crm"
	"aphel/contracts/dashboard"
	"aphel/contracts/merges"
	contract "aphel/contracts/party"
	"aphel/contracts/people"
	"aphel/contracts/timeline"
	"aphel/contracts/webhooks"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/httpapi"
	"aphel/module"
	"aphel/native"
	"aphel/party"
	"aphel/query"
	"aphel/record"
	"aphel/records"
	"aphel/tenant"
)

const peopleInContext = 10

var Module = module.Module{
	Key:         people.Key,
	Name:        "People",
	Description: "Contacts and their links to organizations",
	Requires:    []string{"organizations"},
	Contracts:   []module.Contract{people.Contract, contract.Contract},
	Entities:    []*record.Entity{entity},
	Extends:     []record.Addition{{Type: kind, Managed: []field.Spec{{Key: birthday, Labels: field.Localized("Birthday", "Data de aniversário"), Type: field.Date}}}},
	Tables:      []string{table, "people_organizations"},
	Routes:      routes,
	Permissions: []access.Definition{
		{Permission: people.Read, RecordScoped: true},
		{Permission: people.Create, RecordScoped: true},
		{Permission: people.Update, RecordScoped: true},
		{Permission: people.Delete, RecordScoped: true},
		{Permission: people.Export, RecordScoped: true},
		{Permission: people.Archive, RecordScoped: true, Roles: []string{"admin", "manager", "member"}},
	},
	Public: party.PublicEvents("contact", people.Resource, "contact"),
	Extensions: append([]any{
		party.Identified(kind), purged, merges.Owner(merging), merges.References(references{}), party.Engagement(kind, table), loader,
		people.Companies(companies{}), people.PrimaryOrganizations(primary{}), associations, timeline.EventScope(companyEvents),
		contextSource, summarySource, birthdaysWidget,
	}, operations...),
	Migrations: []module.Migration{
		{Version: 1, Description: "create people", File: "0001_create_people.sql"},
		{Version: 2, Description: "add tax id", File: "0002_add_tax_id.sql"},
	},
}

func routes(r *httpapi.Group) {
	native.Routes[request](r, native.Collection{Path: "/people", Param: "contact_id", Kind: kind, Missing: missing})
	linkRoutes(r)
}

var loader = &webhooks.Loader{Resource: kind, Load: func(ctx context.Context, id string) (any, error) {
	found, err := native.Visible(ctx, kind, id)
	if err == nil && found == nil {
		err = missing()
	}
	return found, err
}}

var purged = &record.Hooks{
	Priority: module.UsualPriority, Types: []string{companyKind},
	Purged: func(ctx context.Context, tx *database.Tx, _ *record.Entity, subject change.Ref) error {
		return unlinkCompany(ctx, tx, subject.ID)
	},
}

var operations = []any{
	module.Handle(people.LinkOrganization, module.Spec{
		Description: "Link one more organization to a person: { person_id, organization_id } -> { changed }. Nothing happens when they are already linked; without a main organization, it becomes the main one",
		Effect:      module.Writes, Durable: true, Idempotent: true,
	}, func(ctx context.Context, pair people.Pair) (people.Linked, error) {
		changed, err := companies{}.Link(ctx, string(pair.PersonID), string(pair.OrganizationID))
		return people.Linked{Changed: changed}, err
	}),
	module.Handle(people.UnlinkOrganization, module.Spec{
		Description: "Remove an additional organization from a person: { person_id, organization_id } -> { changed }. The main organization is never removed",
		Effect:      module.Writes, Durable: true, Idempotent: true,
	}, func(ctx context.Context, pair people.Pair) (people.Linked, error) {
		changed, err := companies{}.Unlink(ctx, string(pair.PersonID), string(pair.OrganizationID))
		return people.Linked{Changed: changed}, err
	}),
}

type references struct{}

func (references) Move(ctx context.Context, tx *database.Tx, recordType, from, to string) (map[string]int64, error) {
	return moveReferences(ctx, tx, recordType, from, to)
}

type primary struct{}

func maintained(ctx context.Context, targets []string) error {
	scope, err := access.From(ctx)
	switch {
	case err != nil:
		return err
	case !scope.IsSystem():
		return fault.New(fault.Forbidden, "", "primary organization maintenance requires system scope")
	case len(targets) > mostTargets:
		return fault.New(fault.Validation, "", "at most 1000 primary organization targets may be requested")
	}
	return nil
}

func (primary) ByPeople(ctx context.Context, ids []string, withDeleted bool) ([]people.PrimaryOrganization, error) {
	if err := maintained(ctx, ids); err != nil || len(ids) == 0 {
		return nil, err
	}
	return primaryOf(ctx, ids, withDeleted)
}

func (primary) PeoplePage(ctx context.Context, organizations []string, after string) ([]people.PrimaryOrganization, error) {
	if err := maintained(ctx, organizations); err != nil || len(organizations) == 0 {
		return nil, err
	}
	return primaryPage(ctx, organizations, after)
}

var associations = &contract.Associations{Target: companyKind, Linked: func(ctx context.Context, partyType string, ids []string) ([]string, error) {
	if partyType != kind || access.Require(ctx, people.Read) != nil {
		return nil, nil
	}
	owner, err := native.EntityOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	set, err := fields.Visible(ctx, owner)
	if err != nil || set.Hides(companyField) {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	visible, err := query.Among(ctx, db, owner, ids)
	if err != nil || len(visible) == 0 {
		return nil, err
	}
	return companiesLinked(ctx, visible)
}}

func companyEvents(ctx context.Context, s *database.Statement, subject change.Ref) error {
	if subject.Type != companyKind || access.Require(ctx, people.Read) != nil {
		return nil
	}
	owner, enabled, err := module.EnabledEntity(ctx, kind)
	if err != nil || !enabled {
		return err
	}
	plan, err := query.Prepare(ctx, owner, &query.Query{Archived: query.WithArchived, Limit: 1})
	if err != nil {
		return err
	}
	plan.Filter = append(plan.Filter, query.Matching("{record}.company_id = ?", subject.ID))
	if err := plan.Constrain(ctx); err != nil {
		return err
	}
	s.Add(" OR (e.record_type = ? AND e.record_id IN (", kind).Append(plan.IDs()).Add("))")
	return nil
}

var summarySource = &dashboard.Source{
	Key: "people.summary", Collection: "summary", Available: func(scope *access.Scope) bool { return scope.Has(people.Read) },
	Data: func(ctx context.Context, view *dashboard.View, _ map[string]any) (any, error) {
		owner, enabled, err := module.EnabledEntity(ctx, kind)
		if err != nil {
			return nil, err
		}
		totals := map[string]any{"previous": nil}
		if view.Previous != nil {
			totals["previous"] = map[string]any{}
		}
		if !enabled || access.Require(ctx, people.Read) != nil {
			return totals, nil
		}
		wanted := &query.Query{Archived: query.WithoutArchived, Limit: 1}
		if filters := view.Filters(); len(filters) > 0 {
			wanted.Filter = query.And(filters...)
		}
		_, totals["contacts_total"], err = query.List(ctx, owner, wanted)
		return totals, err
	},
}

var contextSource = &ai.ContextSource{
	Key: "people.of_company", Applies: func(subject string) bool { return subject == crm.Company },
	Sections: func(ctx context.Context, request *ai.ContextRequest) ([]ai.Section, error) {
		items, _, err := records.Rows(ctx, kind, &query.Query{Filter: query.Where(companyField, "eq", request.ID), Archived: query.WithoutArchived, Limit: peopleInContext})
		if err != nil {
			return nil, err
		}
		section, listed := ai.Section{Key: "people", Sources: []ai.Source{}}, []any{}
		for _, item := range items {
			projected := map[string]any{}
			for _, key := range []string{nameField, jobField} {
				if value, visible := item[key]; visible {
					projected[key] = value
				}
			}
			if source, identified := ai.SourceOf(kind, item); identified {
				section.Sources = append(section.Sources, source)
			}
			clean, err := request.Clean(ctx, kind, projected)
			if err != nil {
				return nil, err
			}
			listed = append(listed, clean)
		}
		section.Data = listed
		return []ai.Section{section}, nil
	},
}

var merging = &native.Merging{
	Kind: kind, Kept: firstField, NotFound: missing, Name: fullName,
	Keys: []string{
		firstField, lastField, "email", "phone", "mobile", jobField, companyField, "owner_id",
		"address_street", "address_number", "address_complement", "address_district", "address_city", "address_state",
		"address_postal_code", "address_country", "source", "notes",
	},
	Persisting: func(ctx context.Context, tx *database.Tx, merge *native.Merge) error {
		person, added := merge.Primary.Record.ID, []string{}
		for _, known := range []*record.Snapshot{merge.Primary, merge.Duplicate} {
			company, linked := known.Values[companyField].(string)
			if !linked || merge.Merged[companyField] == company || slices.Contains(added, company) {
				continue
			}
			existing, err := findLink(ctx, person, company)
			if err != nil {
				return err
			}
			if existing == nil {
				added = append(added, company)
				if err := insertLink(ctx, tx, person, company, nil); err != nil {
					return err
				}
			}
		}
		return nil
	},
}
