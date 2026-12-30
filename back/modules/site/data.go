package site

import (
	"context"
	"log/slog"
	"slices"
	"strings"

	"aphel/contracts/site"
	"aphel/fault"
	"aphel/module"
	"aphel/query"
	"aphel/record"
	"aphel/records"
)

const (
	singleSort   = "-updated_at"
	publishedAt  = "published_at"
	customFields = "custom_fields"
)

type draft struct {
	id     string
	fields map[string]string
	values object
}

type restriction struct{ field, value string }

type listing struct {
	exposure    *site.Exposure
	filters     []query.Filter
	sort        string
	offset      int
	limit       int
	translation string
	draft       *draft
	open        bool
}

func equalities(conditions map[string]any) []query.Filter {
	filters := make([]query.Filter, 0, len(conditions))
	for _, field := range sortedKeys(conditions) {
		operator := query.Eq
		if _, many := conditions[field].([]any); many {
			operator = query.In
		}
		filters = append(filters, *query.Where(field, operator, conditions[field]))
	}
	return filters
}

func (r *restriction) filters() []query.Filter {
	if r == nil {
		return nil
	}
	return []query.Filter{*query.Where(r.field, query.Eq, r.value)}
}

func anyOf(field string, ids []string) query.Filter {
	values := make([]any, len(ids))
	for index, id := range ids {
		values[index] = id
	}
	return *query.Where(field, query.In, values)
}

func (l *listing) filter(ctx context.Context) *query.Filter {
	filters := slices.Clone(l.filters)
	if !l.open {
		public := equalities(l.exposure.Conditions)
		if written := strings.TrimSpace(string(l.exposure.Filter)); written != "" && written != "null" {
			declared, err := query.ReadFilter(l.exposure.Filter)
			if err != nil {
				slog.WarnContext(ctx, "invalid site exposure filter; nothing is public", "entity", l.exposure.Entity, "error", err)
				declared = query.Where("id", query.IsEmpty, nil)
			}
			public = append(public, *declared)
		}
		filters = append(public, filters...)
	}
	switch len(filters) {
	case 0:
		return nil
	case 1:
		return &filters[0]
	}
	return query.And(filters...)
}

func exposedEntity(ctx context.Context, exposure *site.Exposure) (*record.Entity, error) {
	entity, known, err := module.EnabledEntity(ctx, exposure.Entity)
	if err == nil && !known {
		err = fault.New(fault.Validation, "", "unknown record type "+exposure.Entity)
	}
	return entity, err
}

func (l *listing) run(ctx context.Context) ([]object, int, error) {
	ctx = asSite(ctx)
	entity, err := exposedEntity(ctx, l.exposure)
	if err != nil {
		return nil, 0, err
	}
	var sort []query.Sort
	if l.sort != "" {
		sort = query.ParseSort(l.sort)
	}
	ids, total, err := query.List(ctx, entity, &query.Query{Filter: l.filter(ctx), Sort: sort, Archived: "exclude", Offset: l.offset, Limit: l.limit})
	if err != nil {
		return nil, 0, err
	}
	rows, err := records.Listed(ctx, entity, ids)
	if err != nil {
		return nil, 0, err
	}
	found := make([]object, len(rows))
	for index, row := range rows {
		shown, err := plainObject(row)
		if err != nil {
			return nil, 0, err
		}
		found[index] = l.project(shown)
	}
	return found, total, nil
}

func (l *listing) first(ctx context.Context) (object, error) {
	l.limit = 1
	found, _, err := l.run(ctx)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return found[0], nil
}

func hasContent(value any) bool {
	if text, isText := value.(string); isText {
		return strings.TrimSpace(text) != ""
	}
	return value != nil
}

func translationsOf(record object, field string) object {
	known, _ := parsed(textAt(record, field+site.TranslationsSuffix)).(object)
	return known
}

func translatedLanguages(exposure *site.Exposure, record object) []string {
	languages := []string{}
	for _, field := range exposure.Fields {
		known := translationsOf(record, field)
		for _, language := range sortedKeys(known) {
			if hasContent(known[language]) && !slices.Contains(languages, language) {
				languages = append(languages, language)
			}
		}
	}
	return languages
}

func (l *listing) project(record object) object {
	custom, _ := record[customFields].(object)
	delete(record, customFields)
	for field, value := range custom {
		if _, present := record[field]; !present {
			record[field] = value
		}
	}
	if l.draft != nil {
		for _, target := range sortedKeys(l.draft.fields) {
			record[target] = record[l.draft.fields[target]]
		}
	}
	if l.translation != "" {
		for _, field := range l.exposure.Fields {
			if value := translationsOf(record, field)[l.translation]; hasContent(value) {
				record[field] = value
			}
		}
	}
	if l.draft != nil {
		for target, value := range l.draft.values {
			record[target] = value
		}
	}
	for field := range record {
		if !l.exposure.Exposes(field) {
			delete(record, field)
		}
	}
	return record
}

func publicRecord(ctx context.Context, exposure *site.Exposure, field, value string, within *restriction, translation string) (object, error) {
	filters := append([]query.Filter{*query.Where(field, query.Eq, value)}, within.filters()...)
	return (&listing{exposure: exposure, filters: filters, translation: translation}).first(ctx)
}

func singleRecord(ctx context.Context, exposure *site.Exposure, conditions map[string]any, translation string) (object, error) {
	return (&listing{exposure: exposure, filters: equalities(conditions), sort: singleSort, translation: translation}).first(ctx)
}

func draftRecord(ctx context.Context, exposure *site.Exposure, chosen *draft, conditions map[string]any, translation string) (object, error) {
	if chosen == nil {
		return nil, nil
	}
	filters := append(equalities(conditions), *query.Where("id", query.Eq, chosen.id))
	return (&listing{exposure: exposure, filters: filters, sort: singleSort, translation: translation, draft: chosen, open: true}).first(ctx)
}

func matching(ctx context.Context, exposure *site.Exposure, conditions map[string]any, sort string, limit int, translation string) ([]object, error) {
	found, _, err := (&listing{exposure: exposure, filters: equalities(conditions), sort: sort, limit: limit, translation: translation}).run(ctx)
	return found, err
}

func countOf(ctx context.Context, exposure *site.Exposure, state string) (int, error) {
	ctx = asSite(ctx)
	entity, err := exposedEntity(ctx, exposure)
	if err != nil {
		return 0, err
	}
	_, total, err := query.List(ctx, entity, &query.Query{Filter: query.Where(stateField, query.Eq, state), Archived: "exclude", Limit: 1})
	return total, err
}

func neighbour(ctx context.Context, exposure *site.Exposure, record object, older bool, within *restriction, translation string) (object, error) {
	operator, sort := query.Gt, publishedAt
	if older {
		operator, sort = query.Lt, "-"+publishedAt
	}
	filters := append([]query.Filter{*query.And(
		*query.Where(publishedAt, operator, textAt(record, publishedAt)), *query.Where("id", query.Neq, textAt(record, "id")),
	)}, within.filters()...)
	return (&listing{exposure: exposure, filters: filters, sort: sort, translation: translation}).first(ctx)
}
