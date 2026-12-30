package email

import (
	"cmp"
	"context"
	"slices"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/crm"
	contract "aphel/contracts/party"
	"aphel/fields"
	"aphel/module"
	"aphel/party"
	"aphel/query"
	"aphel/record"
	"aphel/records"
)

const mostListed = 1000

func contactsOf(ctx context.Context, addresses []string, archivedToo bool) (map[string]string, error) {
	found, err := party.Find(ctx, party.Lookup{Kind: contract.Email, Values: addresses, Types: []string{crm.Contact}, WithoutArchived: !archivedToo})
	people := map[string]string{}
	for _, match := range found {
		if people[match.Value] == "" {
			people[match.Value] = match.Record.ID
		}
	}
	return people, err
}

func partiesOf(ctx context.Context, addresses []string) ([]change.Ref, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	var kinds []string
	for _, entity := range registry.All() {
		if entity.Type != crm.Contact {
			kinds = append(kinds, entity.Type)
		}
	}
	if len(kinds) == 0 {
		return nil, nil
	}
	found, err := party.Find(ctx, party.Lookup{Kind: contract.Email, Values: addresses, Types: kinds})
	var parties []change.Ref
	for _, match := range found {
		if !slices.Contains(parties, match.Record) {
			parties = append(parties, match.Record)
		}
	}
	return parties, err
}

func companyWithDomain(ctx context.Context, domain string) (*string, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	entity := registry.Find(crm.Company)
	if entity == nil {
		return nil, nil
	}
	scope, err := access.From(ctx)
	if err != nil || !scope.Has(entity.Read) {
		return nil, err
	}
	set, err := fields.Visible(ctx, entity)
	if err != nil || set.Hides("domain") {
		return nil, err
	}
	for _, archived := range []query.Archived{query.WithoutArchived, query.OnlyArchived} {
		found, _, err := query.List(ctx, entity, &query.Query{
			Filter: query.Where("domain", query.Eq, domain), Sort: []query.Sort{{Field: "created_at"}, {Field: "id"}}, Archived: archived, Limit: 1,
		})
		if err != nil {
			return nil, err
		}
		if len(found) > 0 {
			return &found[0], nil
		}
	}
	return nil, nil
}

func associatedWith(ctx context.Context, contacts []string, openDeals bool) ([]change.Ref, error) {
	if len(contacts) == 0 {
		return nil, nil
	}
	sources, err := module.Extensions[*contract.Associations](ctx)
	if err != nil {
		return nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	var associated []change.Ref
	for _, source := range sources {
		entity := registry.Find(source.Target)
		if source.Target != crm.Company && !(openDeals && source.Target == crm.Deal) || entity == nil || !scope.Has(entity.Read) {
			continue
		}
		candidates, err := source.Linked(ctx, crm.Contact, contacts)
		if err != nil {
			return nil, err
		}
		for batch := range slices.Chunk(candidates, mostListed) {
			wanted := query.ByID(batch...)
			wanted.Archived = query.WithoutArchived
			ids, _, err := query.List(ctx, entity, wanted)
			if err != nil {
				return nil, err
			}
			for _, id := range ids {
				associated = append(associated, change.Ref{Type: source.Target, ID: id})
			}
		}
	}
	slices.SortFunc(associated, func(left, right change.Ref) int {
		return cmp.Or(cmp.Compare(left.Type, right.Type), cmp.Compare(left.ID, right.ID))
	})
	return slices.Compact(associated), nil
}

func captureContact(ctx context.Context, mailbox *Mailbox, settings *CaptureSettings, address string, name *string, direction Direction) (*string, error) {
	person, enabled, err := module.EnabledEntity(ctx, crm.Contact)
	if err != nil || !enabled {
		return nil, err
	}
	opposite := inbound
	if direction == inbound {
		opposite = outbound
	}
	exchanged, err := hasExchanged(ctx, mailbox.ID, address, opposite)
	if err != nil || !exchanged {
		return nil, err
	}
	first, last := personName(name, address)
	values := map[string]any{"first_name": first, "email": address, "source": "email"}
	if last != nil {
		values["last_name"] = *last
	}
	domain := domainOf(address)
	if settings.CreateCompanies && !contract.PersonalDomain(domain) {
		companyID, err := captureCompany(ctx, domain)
		if err != nil {
			return nil, err
		}
		if companyID != nil {
			values["company_id"] = *companyID
		}
	}
	defaults, err := party.CaptureDefaults(ctx, crm.Contact)
	if err != nil {
		return nil, err
	}
	for key, value := range defaults {
		values[key] = value
	}
	return captured(ctx, person, values)
}

func captureCompany(ctx context.Context, domain string) (*string, error) {
	entity, enabled, err := module.EnabledEntity(ctx, crm.Company)
	if err != nil || !enabled {
		return nil, err
	}
	known, err := companyWithDomain(ctx, domain)
	if err != nil || known != nil {
		return known, err
	}
	return captured(ctx, entity, map[string]any{"name": companyName(domain), "domain": domain, "source": "email"})
}

func captured(ctx context.Context, entity *record.Entity, values map[string]any) (*string, error) {
	input, err := records.InputFrom(values)
	if err != nil {
		return nil, err
	}
	id, err := records.Create(ctx, entity, input)
	return &id, err
}
