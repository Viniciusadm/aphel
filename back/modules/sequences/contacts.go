package sequences

import (
	"context"
	"slices"
	"strings"

	"aphel/access"
	"aphel/contracts/party"
	"aphel/module"
	"aphel/query"
	"aphel/record"
	"aphel/records"
)

const contactsAtOnce = 1000

type contact struct {
	id       string
	name     string
	email    *string
	archived bool
}

func textIn(shown record.Values, name string) (string, bool) {
	value := shown[name]
	if value == nil {
		custom, _ := shown["custom_fields"].(record.Values)
		value = custom[name]
	}
	switch written := value.(type) {
	case string:
		return written, true
	case *string:
		if written != nil {
			return *written, true
		}
	}
	return "", false
}

func contactFrom(shown record.Values, addresses []string) contact {
	found := contact{archived: shown["archived_at"] != nil}
	found.id, _ = textIn(shown, "id")
	name, named := textIn(shown, "name")
	if !named {
		name, _ = textIn(shown, "title")
	}
	found.name = name
	for _, field := range append([]string{"email"}, addresses...) {
		if written, given := textIn(shown, field); given {
			if address := strings.ToLower(strings.TrimSpace(written)); address != "" {
				found.email = &address
			}
			break
		}
	}
	return found
}

func findContacts(ctx context.Context, kind string, ids []string) (map[string]contact, error) {
	entity, enabled, err := module.EnabledEntity(ctx, kind)
	if err != nil || !enabled {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil || !scope.Has(entity.Read) {
		return nil, err
	}
	points, _ := party.PointsOf(entity)
	addresses := points.Fields(party.Email)
	wanted := slices.Compact(slices.Sorted(slices.Values(ids)))
	contacts := make(map[string]contact, len(wanted))
	for batch := range slices.Chunk(wanted, contactsAtOnce) {
		shown, _, err := records.Rows(ctx, kind, query.ByID(batch...))
		if err != nil {
			return nil, err
		}
		for _, item := range shown {
			found := contactFrom(item, addresses)
			contacts[found.id] = found
		}
	}
	return contacts, nil
}

func findContact(ctx context.Context, kind, id string) (*contact, error) {
	found, err := findContacts(ctx, kind, []string{id})
	if one, known := found[id]; known && err == nil {
		return &one, nil
	}
	return nil, err
}

func identify(ctx context.Context, found []enrollment) error {
	byKind := map[string][]string{}
	for index := range found {
		byKind[found[index].recordType] = append(byKind[found[index].recordType], found[index].ContactID)
	}
	for kind, ids := range byKind {
		contacts, err := findContacts(ctx, kind, ids)
		if err != nil {
			return err
		}
		for index := range found {
			if one, known := contacts[found[index].ContactID]; known && found[index].recordType == kind {
				found[index].ContactName, found[index].ContactEmail = one.name, one.email
			}
		}
	}
	return nil
}
