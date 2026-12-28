package records

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/fault"
	"aphel/module"
	"aphel/query"
	"aphel/record"
	"aphel/tenant"
)

const mostRows = 1000

func Rows(ctx context.Context, kind string, wanted *query.Query) ([]record.Values, int, error) {
	return rows(ctx, kind, wanted, Listed)
}

func RoutedRows(ctx context.Context, kind string, wanted *query.Query) ([]record.Values, int, error) {
	return rows(ctx, kind, wanted, Routed)
}

func rows(ctx context.Context, kind string, wanted *query.Query, present Presenter) ([]record.Values, int, error) {
	if wanted.Limit < 1 || wanted.Limit > mostRows {
		return nil, 0, fault.New(fault.Validation, "", "record context limit must be between 1 and 1000")
	}
	entity, enabled, err := module.EnabledEntity(ctx, kind)
	if err != nil || !enabled {
		return nil, 0, err
	}
	if known, native := entity.Handler.(*Kind); native && known.Search != nil {
		searched := *wanted
		searched.Search, wanted = known.Search(wanted.Search), &searched
	}
	ids, total, err := query.List(ctx, entity, wanted)
	if err != nil {
		return nil, 0, err
	}
	items, err := present(ctx, entity, ids)
	return items, total, err
}

type Need int

const (
	Reading Need = iota
	Updating
)

func unreadable() error {
	return fault.New(fault.NotFound, CodeNotFound, "the record does not exist or you cannot read it")
}

func Accessible(ctx context.Context, kind, written string, need Need) (subject change.Ref, err error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return subject, err
	}
	if _, err := registry.Require(kind); err != nil {
		return subject, err
	}
	entity, enabled, err := module.EnabledEntity(ctx, kind)
	if err != nil {
		return subject, err
	}
	if !enabled {
		return subject, unreadable()
	}
	permission := entity.Read
	if need == Updating && entity.Update != "" {
		permission = entity.Update
	}
	scope, err := access.From(ctx)
	if err != nil {
		return subject, err
	}
	if _, err := scope.Visible(permission); err != nil {
		return subject, err
	}
	id, ok := clock.ParseID(strings.TrimSpace(written))
	if !ok {
		return subject, unreadable()
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return subject, err
	}
	found, err := Reachable(ctx, db, entity, permission, id, "")
	if err == nil && !found {
		err = unreadable()
	}
	return entity.Ref(id), err
}

type CreationGuard func(ctx context.Context, kind string) (owner string, err error)

func CreationReservedBy(ctx context.Context, kind string) (string, error) {
	guards, err := module.Extensions[CreationGuard](ctx)
	if err != nil {
		return "", err
	}
	for _, guard := range guards {
		if owner, err := guard(ctx, kind); err != nil || owner != "" {
			return owner, err
		}
	}
	return "", nil
}

type Include struct {
	Key      string
	Supports func(ctx context.Context, kind string) (bool, error)
	Load     func(ctx context.Context, kind string, ids []string) (map[string]any, error)
}

type Includes struct {
	kind   string
	chosen []*Include
}

func IncludesOf(r *http.Request, kind string) (*Includes, error) {
	ctx := r.Context()
	declared, err := module.Extensions[*Include](ctx)
	if err != nil {
		return nil, err
	}
	available := map[string]*Include{}
	for _, known := range declared {
		supported, err := known.Supports(ctx, kind)
		if err != nil {
			return nil, err
		}
		if !supported {
			continue
		}
		if available[known.Key] != nil {
			return nil, fault.New(fault.Internal, "", "duplicate record include "+known.Key)
		}
		available[known.Key] = known
	}
	includes := &Includes{kind: kind}
	for name := range strings.SplitSeq(r.URL.Query().Get("include"), ",") {
		name = strings.TrimSpace(name)
		switch known := available[name]; {
		case name == "" || slices.Contains(includes.chosen, known) && known != nil:
		case known == nil:
			return nil, fault.Field("invalid include", "include", name+" is not available; allowed: "+strings.Join(slices.Sorted(maps.Keys(available)), ", "))
		default:
			includes.chosen = append(includes.chosen, known)
		}
	}
	return includes, nil
}

func (i *Includes) Enrich(ctx context.Context, items []record.Values) error {
	if len(i.chosen) == 0 || len(items) == 0 {
		return nil
	}
	if len(items) > mostRows {
		return fault.New(fault.Validation, "", "record includes accept at most 1000 records")
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		id, ok := item["id"].(string)
		if !ok {
			return fault.New(fault.Internal, "", "included record must have a string id")
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	for _, source := range i.chosen {
		loaded, err := source.Load(ctx, i.kind, ids)
		if err != nil {
			return err
		}
		for _, item := range items {
			value, found := loaded[item["id"].(string)]
			if !found {
				continue
			}
			if _, taken := item[source.Key]; taken {
				return fault.New(fault.Internal, "", "record include "+source.Key+" conflicts with a response field")
			}
			item[source.Key] = value
		}
	}
	return nil
}
