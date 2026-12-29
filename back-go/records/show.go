package records

import (
	"context"
	"encoding/json"

	"aphel/access"
	"aphel/clock"
	"aphel/fault"
	"aphel/fields"
	"aphel/payload"
	"aphel/query"
	"aphel/record"
	"aphel/tenant"
)

func Missing() error { return fault.New(fault.NotFound, CodeNotFound, "record was not found") }

func IsMissing(entity *record.Entity, err error) bool {
	kind, unsupported := kindOf(entity)
	return unsupported == nil && fault.Is(err, fault.From(kind.missing()).Code)
}

func ReadBody(entity *record.Entity, content json.RawMessage) (*Input, error) {
	kind, err := kindOf(entity)
	if err != nil {
		return nil, err
	}
	if kind.Body != nil {
		return kind.Body(entity, content)
	}
	var body any
	if err := payload.Decode(content, &body); err != nil {
		return nil, err
	}
	values, ok := body.(record.Values)
	if !ok {
		return nil, fault.New(fault.Validation, "", "record values must be an object")
	}
	return InputFrom(values)
}

func Load(ctx context.Context, entity *record.Entity, id string) (record.Values, error) {
	if known, ok := entity.Handler.(*Kind); ok && known.Guard != nil {
		scope, err := access.From(ctx)
		if err != nil {
			return nil, err
		}
		if scope.Require(entity.Read) == nil && known.Guard(scope, entity.Read) != nil {
			return nil, nil
		}
	}
	return loaded(ctx, entity, id, Listed)
}

func LoadRouted(ctx context.Context, entity *record.Entity, id string) (record.Values, error) {
	return loaded(ctx, entity, id, Routed)
}

func Routed(ctx context.Context, entity *record.Entity, ids []string) ([]record.Values, error) {
	if known, ok := entity.Handler.(*Kind); ok && known.Routed != nil && len(ids) > 0 {
		return known.Routed(ctx, entity, ids)
	}
	return Listed(ctx, entity, ids)
}

func loaded(ctx context.Context, entity *record.Entity, id string, present Presenter) (record.Values, error) {
	if known, ok := entity.Handler.(*Kind); ok && known.Guard != nil {
		scope, err := access.From(ctx)
		if err != nil {
			return nil, err
		}
		if err := known.Guard(scope, entity.Read); err != nil {
			return nil, err
		}
	}
	if id == "" {
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	visible, err := query.Among(ctx, db, entity, []string{id})
	if err != nil {
		return nil, err
	}
	items, err := present(ctx, entity, visible)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	return items[0], nil
}

func Listed(ctx context.Context, entity *record.Entity, ids []string) ([]record.Values, error) {
	if len(ids) == 0 {
		return []record.Values{}, nil
	}
	if known, ok := entity.Handler.(*Kind); ok && known.Show != nil {
		return known.Show(ctx, entity, ids)
	}
	items, err := snapshots(ctx, entity, ids)
	if err != nil {
		return nil, err
	}
	return items, Show(ctx, entity, items)
}

func snapshots(ctx context.Context, entity *record.Entity, ids []string) ([]record.Values, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	system, err := systemValues(ctx, db, entity, ids, every, "")
	if err != nil {
		return nil, err
	}
	set, err := fields.All(ctx, entity)
	if err != nil {
		return nil, err
	}
	custom, err := set.Values(ctx, db, ids)
	if err != nil {
		return nil, err
	}
	archived, err := archiveMoments(ctx, db, entity, ids)
	if err != nil {
		return nil, err
	}
	items := make([]record.Values, 0, len(ids))
	for _, id := range ids {
		item := system[id]
		if item == nil {
			continue
		}
		if entity.ArchivedColumn != "" {
			item["archived_at"] = nil
			if moment := archived[id]; moment != nil {
				item["archived_at"] = clock.Offset(*moment)
			}
		}
		values := custom[id]
		if values == nil {
			values = record.Values{}
		}
		item["id"], item["record_type"], item["entity"], item[fields.CustomPrefix] = id, entity.Type, entity.Name(), values
		items = append(items, item)
	}
	return items, nil
}

func Rewrite(ctx context.Context, entity *record.Entity, id string, values record.Values) (record.Values, error) {
	content, err := payload.Encode(values)
	if err != nil {
		return nil, err
	}
	input, err := ReadBody(entity, content)
	if err != nil {
		return nil, err
	}
	if err := Update(ctx, entity, id, input); err != nil {
		return nil, err
	}
	return Load(ctx, entity, id)
}
