package bots

import (
	"context"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/conditions"
	"aphel/contracts/crm"
	"aphel/fields"
	"aphel/module"
	"aphel/query"
	"aphel/record"
	"aphel/records"
)

type person struct {
	values record.Values
	known  *conditions.Context
}

func (p *person) matches(filter *query.Filter) bool {
	return p != nil && p.known.Matches(filter, p.values)
}

func loadPerson(ctx context.Context, party *change.Ref) (*person, error) {
	if party == nil || party.Type != crm.Contact {
		return nil, nil
	}
	entity, enabled, err := module.EnabledEntity(ctx, party.Type)
	if err != nil || !enabled {
		return nil, err
	}
	values, err := records.Load(ctx, entity, party.ID)
	if err != nil || values == nil {
		return nil, err
	}
	set, err := fields.Visible(ctx, entity)
	if err != nil {
		return nil, err
	}
	zone, err := query.Zone(ctx)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	return &person{values, &conditions.Context{Now: clock.Now(), Zone: zone, UserID: scope.UserID, Types: conditions.TypesOf(set)}}, nil
}

func (f *flow) profileOf(ctx context.Context, party *change.Ref) (chosen, first string, err error) {
	known := f.Definition.Profiles
	var asked *person
	loaded := false
	for index := range known {
		filter := known[index].filter()
		if filter != nil && !loaded {
			if asked, err = loadPerson(ctx, party); err != nil {
				return "", "", err
			}
			loaded = true
		}
		if filter == nil || asked.matches(filter) {
			return known[index].Key, known[index].Menu, nil
		}
	}
	if last := len(known) - 1; last >= 0 {
		return known[last].Key, known[last].Menu, nil
	}
	if len(f.Definition.Menus) > 0 {
		first = f.Definition.Menus[0].Key
	}
	return "", first, nil
}
