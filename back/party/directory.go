package party

import (
	"context"
	"maps"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/organizations"
	contract "aphel/contracts/party"
	"aphel/contracts/people"
	"aphel/fault"
	"aphel/fields"
	"aphel/module"
	"aphel/query"
	"aphel/record"
	"aphel/records"
)

const (
	CodeIdentifierTaken = "party_identifier_taken"

	valuesAtOnce = 100
	rowsAtOnce   = 1000
)

type Lookup struct {
	Kind            contract.PointKind
	Scheme          string
	Values          []string
	Types           []string
	WithoutArchived bool
}

type Match struct {
	Record change.Ref
	Field  string
	Value  string
}

func (l *Lookup) normalized() []string {
	wanted := map[string]bool{}
	for _, value := range l.Values {
		switch {
		case l.Scheme != "":
			if code := NormalizeIdentifier(l.Scheme, value); code != "" {
				wanted[code] = true
			}
		case l.Kind == contract.Phone:
			for _, variant := range PhoneVariants(value) {
				wanted[variant] = true
			}
		default:
			if address := strings.ToLower(strings.TrimSpace(value)); strings.Contains(address, "@") {
				wanted[address] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(wanted))
}

func (l *Lookup) fields(entity *record.Entity) []string {
	points, declared := contract.PointsOf(entity)
	switch {
	case !declared:
		return nil
	case l.Scheme != "":
		return points.IdentifierFields(l.Scheme)
	}
	return points.Fields(l.Kind)
}

func (l *Lookup) matches(stored, wanted string) bool {
	switch {
	case l.Scheme != "":
		return NormalizeIdentifier(l.Scheme, stored) == wanted
	case l.Kind == contract.Phone:
		return stored == wanted
	}
	return strings.EqualFold(stored, wanted)
}

func Find(ctx context.Context, lookup Lookup) ([]Match, error) {
	values := lookup.normalized()
	if len(values) == 0 {
		return nil, nil
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	var found []Match
	for _, entity := range registry.All() {
		if len(lookup.Types) > 0 && !slices.Contains(lookup.Types, entity.Type) || !scope.Has(entity.Read) {
			continue
		}
		keys := lookup.fields(entity)
		if len(keys) == 0 {
			continue
		}
		set, err := fields.VisibleTo(ctx, scope, entity)
		if err != nil {
			return nil, err
		}
		if keys = slices.DeleteFunc(keys, set.Hides); len(keys) == 0 {
			continue
		}
		for batch := range slices.Chunk(values, valuesAtOnce) {
			matched, err := lookup.among(ctx, entity, keys, batch)
			if err != nil {
				return nil, err
			}
			found = append(found, matched...)
		}
	}
	return found, nil
}

func (l *Lookup) among(ctx context.Context, entity *record.Entity, keys, values []string) ([]Match, error) {
	conditions := make([]query.Filter, len(keys))
	for index, key := range keys {
		conditions[index] = *query.Where(key, "in", anyOf(values))
	}
	wanted := &query.Query{Filter: query.Or(conditions...), Sort: query.ParseSort("created_at,id"), Archived: query.WithArchived, Limit: rowsAtOnce}
	if l.WithoutArchived {
		wanted.Archived = query.WithoutArchived
	}
	var found []Match
	for {
		items, _, err := records.Rows(ctx, entity.Type, wanted)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			found = append(found, l.matched(entity, item, keys, values)...)
		}
		if len(items) < rowsAtOnce {
			return found, nil
		}
		wanted.Offset += rowsAtOnce
	}
}

func (l *Lookup) matched(entity *record.Entity, item record.Values, keys, values []string) []Match {
	id, identified := item["id"].(string)
	if !identified {
		return nil
	}
	var found []Match
	for _, key := range keys {
		stored, written := textOf(item[key])
		if !written {
			continue
		}
		if at := slices.IndexFunc(values, func(wanted string) bool { return l.matches(stored, wanted) }); at >= 0 {
			found = append(found, Match{entity.Ref(id), key, values[at]})
		}
	}
	return found
}

func textOf(value any) (string, bool) {
	switch value := value.(type) {
	case string:
		return value, true
	case *string:
		if value != nil {
			return *value, true
		}
	}
	return "", false
}

func anyOf(values []string) []any {
	list := make([]any, len(values))
	for index, value := range values {
		list[index] = value
	}
	return list
}

func FindOne(ctx context.Context, lookup Lookup) (*change.Ref, error) {
	found, err := Find(ctx, lookup)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0].Record, nil
}

func CheckIdentifiers(ctx context.Context, write *record.Write) error {
	points, declared := contract.PointsOf(write.Entity)
	if !declared {
		return nil
	}
	system := access.With(ctx, access.System())
	var problems fault.Problems
	for _, identifier := range points.Identifiers {
		if !write.Touches(identifier.Field) {
			continue
		}
		written, _ := textOf(write.Values[identifier.Field])
		value := NormalizeIdentifier(identifier.Scheme, written)
		if value == "" {
			continue
		}
		others, _, err := query.List(system, write.Entity, &query.Query{
			Filter:   query.And(*query.Where(identifier.Field, "eq", value), *query.Where("id", "neq", write.Record.ID)),
			Archived: query.WithArchived, Limit: 1,
		})
		if err != nil {
			return err
		}
		if len(others) > 0 {
			problems.Check(identifier.Field, "another record already has this "+strings.ToUpper(identifier.Scheme))
		}
	}
	if len(problems) == 0 {
		return nil
	}
	failure := fault.Fields("another record already has this identifier", problems...)
	failure.Code = CodeIdentifierTaken
	return failure
}

func CaptureDefaults(ctx context.Context, kind string) (map[string]any, error) {
	sources, err := module.Extensions[contract.CaptureDefaults](ctx)
	if err != nil {
		return nil, err
	}
	values := map[string]any{}
	for _, source := range sources {
		more, err := source(ctx, kind)
		if err != nil {
			return nil, err
		}
		for key, value := range more {
			if _, repeated := values[key]; repeated {
				return nil, fault.New(fault.Internal, "", "multiple party capture defaults for "+key)
			}
			values[key] = value
		}
	}
	return values, nil
}

func CompaniesOf(ctx context.Context, person string) ([]string, error) {
	sources, err := module.Extensions[*contract.Associations](ctx)
	if err != nil {
		return nil, err
	}
	var found []string
	for _, source := range sources {
		if source.Target != organizations.Record {
			continue
		}
		linked, err := source.Linked(ctx, people.Record, []string{person})
		if err != nil {
			return nil, err
		}
		for _, id := range linked {
			if !slices.Contains(found, id) {
				found = append(found, id)
			}
		}
	}
	return found, nil
}
