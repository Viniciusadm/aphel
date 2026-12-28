package duplicates

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"aphel/access"
	"aphel/contracts/crm"
	"aphel/contracts/party"
	"aphel/fault"
	"aphel/module"
	normal "aphel/party"
	"aphel/record"
)

const notDetected = "is not a record type with duplicate detection"

type family int

const (
	contact family = iota
	company
	generic
)

type rule string

const (
	byEmail       rule = "email"
	byPhone       rule = "phone"
	byNameAndFirm rule = "name_company"
	byDomain      rule = "domain"
	byName        rule = "name"
	byIdentifier  rule = "identifier"
)

var unmergeable = []string{"id", "created_by", "created_at", "updated_at"}

type kind struct {
	*record.Entity
	family family
}

func kindOf(entity *record.Entity) *kind {
	if entity == nil || entity.Title == "" || entity.DeletedColumn == "" || entity.Create == "" || entity.Update == "" || entity.Delete == "" {
		return nil
	}
	if title := entity.Field(entity.Title); title == nil || title.Computed != "" && entity.Type != crm.Contact {
		return nil
	}
	switch entity.Type {
	case crm.Contact:
		return &kind{entity, contact}
	case crm.Company:
		return &kind{entity, company}
	}
	if len(entity.Aliases) == 0 && !dynamic(entity) {
		return nil
	}
	return &kind{entity, generic}
}

func dynamic(entity *record.Entity) bool { return entity.Storage == record.Dynamic }

func kinds(ctx context.Context) ([]*kind, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	var found []*kind
	for _, entity := range registry.All() {
		if known := kindOf(entity); known != nil {
			found = append(found, known)
		}
	}
	slices.SortStableFunc(found, func(left, right *kind) int {
		return cmp.Or(cmp.Compare(left.family, right.family), cmp.Compare(left.Type, right.Type))
	})
	return found, nil
}

func findKind(ctx context.Context, written string) (*kind, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	return kindOf(registry.Find(strings.TrimSpace(written))), nil
}

func requireKind(ctx context.Context, written string) (*kind, error) {
	found, err := findKind(ctx, written)
	if err == nil && found == nil {
		err = fault.Field("invalid record type", "record_type", notDetected)
	}
	return found, err
}

func (k *kind) titleColumn() string {
	if k.family == contact {
		return "full_name"
	}
	return k.Field(k.Title).StoredIn()
}

func (k *kind) identifiers() []record.Alias {
	if k.family == generic {
		return k.Aliases
	}
	return nil
}

func (k *kind) rules() []rule {
	switch {
	case k.family == contact:
		return []rule{byEmail, byPhone, byNameAndFirm}
	case k.family == company:
		return []rule{byDomain, byName}
	case len(k.Aliases) > 0:
		return []rule{byIdentifier, byName}
	}
	return []rule{byName}
}

func (k *kind) phoneColumns() []string {
	if k.family == contact {
		return []string{"phone", "mobile"}
	}
	return []string{"phone"}
}

func (k *kind) summaryColumns() []string {
	if points, declared := party.PointsOf(k.Entity); declared {
		if columns := points.Every(); len(columns) > 0 {
			return columns
		}
	}
	columns := make([]string, len(k.Aliases))
	for index := range k.Aliases {
		columns[index] = k.Aliases[index].Column
	}
	return columns
}

func (k *kind) stored(column string) *record.Field {
	for index := range k.Fields {
		if known := &k.Fields[index]; known.Computed == "" && known.StoredIn() == column {
			return known
		}
	}
	return nil
}

func (k *kind) mergeable() []*record.Field {
	reserved := []string{k.DeletedColumn, k.ArchivedColumn}
	if k.Partition != nil {
		reserved = append(reserved, k.Partition.Column)
	}
	var found []*record.Field
	for index := range k.Fields {
		known := &k.Fields[index]
		if known.Computed == "" && !known.Contributed() && !known.Unavailable && !slices.Contains(unmergeable, known.Key) && !slices.Contains(reserved, known.StoredIn()) && !slices.Contains(k.Locked, known.Key) {
			found = append(found, known)
		}
	}
	return found
}

func (k *kind) comparable(name string) string {
	if k.family == company {
		return companyName(name)
	}
	return normalizedName(name)
}

func normalizeIdentifier(written string, as record.Normalization) string {
	written = strings.TrimSpace(written)
	switch as {
	case record.Lowercase:
		return strings.ToLower(written)
	case record.Domain:
		return normal.NormalizeDomain(written)
	}
	return written
}

func seen(ctx context.Context, permission access.Permission) (*access.Scope, access.Visibility, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, access.Visibility{}, err
	}
	visible, err := scope.Visible(permission)
	return scope, visible, err
}
