package imports

import (
	"context"
	"strings"

	"aphel/database"
	"aphel/module"
	"aphel/party"
	"aphel/query"
	"aphel/record"
	"aphel/tenant"
)

func one(ctx context.Context, sql string, argument any) (string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return "", err
	}
	found, err := database.First(ctx, db, database.Value[string], sql, argument)
	if err != nil || found == nil {
		return "", err
	}
	return *found, nil
}

func memberByEmail(ctx context.Context, email string) (string, error) {
	return one(ctx, "SELECT id FROM users WHERE status = 'active' AND email = ? LIMIT 1", strings.ToLower(strings.TrimSpace(email)))
}

func teamByName(ctx context.Context, name string) (string, error) {
	return one(ctx, "SELECT id FROM teams WHERE name = ? ORDER BY id LIMIT 1", strings.TrimSpace(name))
}

func oldest(ctx context.Context, entity *record.Entity, filters ...query.Filter) (string, error) {
	plan, err := query.Prepare(ctx, entity, &query.Query{
		Filter: query.And(filters...), Sort: []query.Sort{{Field: "created_at"}, {Field: "id"}}, Archived: query.WithArchived, Limit: 1,
	})
	if err != nil {
		return "", err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return "", err
	}
	found, err := database.SelectFirst(ctx, db, database.Value[string], plan.IDs())
	if err != nil || found == nil {
		return "", err
	}
	return *found, nil
}

func anyOf(columns []string, value string) query.Filter {
	filters := make([]query.Filter, len(columns))
	for index, column := range columns {
		filters[index] = *query.Where(column, query.Eq, value)
	}
	return *query.Or(filters...)
}

func duplicateOf(ctx context.Context, entity *record.Entity, columns []string, value string) (string, error) {
	if len(columns) == 0 {
		return "", nil
	}
	return oldest(ctx, entity, anyOf(columns, value))
}

func recordByLabel(ctx context.Context, kind, label string) (string, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return "", err
	}
	entity := registry.Find(kind)
	if entity == nil || entity.Title == "" {
		return "", nil
	}
	label = strings.TrimSpace(label)
	var base []query.Filter
	if entity.Field("is_active") != nil {
		base = append(base, *query.Where("is_active", query.Eq, true))
	}
	id, err := oldest(ctx, entity, append(base[:len(base):len(base)], *query.Where(entity.Title, query.Eq, label))...)
	if err != nil || id != "" {
		return id, err
	}
	var aliases []query.Filter
	for _, alias := range entity.Aliases {
		value := label
		switch alias.As {
		case record.Lowercase:
			value = strings.ToLower(label)
		case record.Domain:
			if value = party.NormalizeDomain(label); strings.Contains(label, " ") {
				value = ""
			}
		}
		if key := fieldIn(entity, alias.Column); key != "" && value != "" {
			aliases = append(aliases, *query.Where(key, query.Eq, value))
		}
	}
	if len(aliases) == 0 {
		return "", nil
	}
	return oldest(ctx, entity, append(base, *query.Or(aliases...))...)
}

func fieldIn(entity *record.Entity, column string) string {
	for index := range entity.Fields {
		if known := &entity.Fields[index]; known.StoredIn() == column {
			return known.Key
		}
	}
	return ""
}
