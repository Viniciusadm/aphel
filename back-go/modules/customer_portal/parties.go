package customer_portal

import (
	"context"
	"slices"
	"strings"

	"aphel/contracts/organizations"
	"aphel/contracts/people"
	"aphel/fault"
	"aphel/module"
	"aphel/query"
	"aphel/record"
	"aphel/records"
)

const codeMissing = "customer_portal_record_not_found"

type party struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Email *string `json:"email"`
}

func written(values record.Values, key string) string {
	switch text := values[key].(type) {
	case string:
		return strings.TrimSpace(text)
	case *string:
		if text != nil {
			return strings.TrimSpace(*text)
		}
	}
	return ""
}

func partyFrom(id string, values record.Values) party {
	found := party{ID: id, Name: written(values, "name")}
	if email := written(values, "email"); email != "" {
		found.Email = &email
	}
	return found
}

func findParty(ctx context.Context, kind, id string) (*party, error) {
	missing := fault.New(fault.NotFound, codeMissing, "registro não encontrado")
	entity, enabled, err := module.EnabledEntity(ctx, kind)
	if err != nil {
		return nil, err
	}
	if !enabled {
		return nil, missing
	}
	values, err := records.Load(ctx, entity, id)
	if err != nil || values == nil {
		return nil, missing
	}
	found := partyFrom(id, values)
	return &found, nil
}

func partiesOf(ctx context.Context, kind string, ids []string) map[string]party {
	found := map[string]party{}
	wanted := slices.Compact(slices.Sorted(slices.Values(ids)))
	if len(wanted) == 0 {
		return found
	}
	items, _, err := records.Rows(ctx, kind, query.ByID(wanted...))
	if err != nil {
		return found
	}
	for _, item := range items {
		if id := written(item, "id"); id != "" {
			found[id] = partyFrom(id, item)
		}
	}
	return found
}

type shownAccess struct {
	ID        string  `json:"id"`
	Person    party   `json:"person"`
	Company   party   `json:"company"`
	Role      string  `json:"role"`
	InvitedAt *string `json:"invited_at"`
	CreatedAt string  `json:"created_at"`
	UpdatedAt string  `json:"updated_at"`
}

func show(ctx context.Context, rows []grant) []shownAccess {
	persons, companies := make([]string, len(rows)), make([]string, len(rows))
	for index, row := range rows {
		persons[index], companies[index] = row.PersonID, row.CompanyID
	}
	known := map[string]map[string]party{
		people.Record: partiesOf(ctx, people.Record, persons), organizations.Record: partiesOf(ctx, organizations.Record, companies),
	}
	pick := func(kind, id string) party {
		if found, ok := known[kind][id]; ok {
			return found
		}
		return party{ID: id}
	}
	shown := make([]shownAccess, len(rows))
	for index, row := range rows {
		shown[index] = row.shown(pick(people.Record, row.PersonID), pick(organizations.Record, row.CompanyID))
	}
	return shown
}
