package setup

import (
	"context"
	"maps"
	"reflect"
	"slices"

	"aphel/contracts/provisioning"
	"aphel/fault"
	"aphel/module"
	"aphel/modules/wasm_runtime/pack"
	"aphel/payload"
	"aphel/query"
	"aphel/record"
	"aphel/records"
)

var uniqueConflicts = []string{"site_path_taken", records.CodeUniqueConflict, codeNotUnique}

func sortedNames[T any](values map[string]T) []string { return slices.Sorted(maps.Keys(values)) }

func identified(action provisioning.Action, id string, values map[string]any) (*provisioning.Outcome, error) {
	named := map[string]any{"id": id}
	for name, value := range values {
		if name != "id" {
			named[name] = value
		}
	}
	written, err := payload.Encode(named)
	return &provisioning.Outcome{Action: action, ID: id, Applied: written}, err
}

func Records(ctx context.Context, request *provisioning.Request) (*provisioning.Outcome, error) {
	if request.Target == "" {
		return nil, pack.Invalid(request.Key + ": a record resource needs target")
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	entity, err := registry.Require(request.Target)
	if err != nil {
		return nil, err
	}
	if request.Existing != nil {
		return reconcile(ctx, entity, request)
	}
	return seed(ctx, entity, request)
}

func snapshot(ctx context.Context, entity *record.Entity, id string) (map[string]any, error) {
	found, err := records.Load(ctx, entity, id)
	if err != nil || found == nil {
		return nil, err
	}
	written, err := payload.Encode(found)
	if err != nil {
		return nil, err
	}
	var current map[string]any
	return current, payload.Decode(written, &current)
}

func reconcile(ctx context.Context, entity *record.Entity, request *provisioning.Request) (*provisioning.Outcome, error) {
	kept := &provisioning.Outcome{Action: provisioning.Removed, ID: request.Existing.ID, Applied: request.Existing.Applied}
	current, err := snapshot(ctx, entity, kept.ID)
	if err != nil || current == nil {
		return kept, err
	}
	var before map[string]any
	untouched := payload.Decode(request.Existing.Applied, &before) == nil && before != nil
	for name, value := range before {
		if name == "id" {
			continue
		}
		found, known := current[name]
		untouched = untouched && known && keeps(name, found, value)
	}
	if !untouched {
		kept.Action = provisioning.UserChanged
		return kept, nil
	}
	input, err := records.ReadBody(entity, request.Data)
	if err != nil {
		return nil, err
	}
	if err := records.Update(ctx, entity, kept.ID, input); err != nil {
		return nil, err
	}
	var values map[string]any
	if err := payload.Decode(request.Data, &values); err != nil {
		return nil, err
	}
	return identified(provisioning.Updated, kept.ID, values)
}

func keeps(name string, found, applied any) bool {
	filled, grouped := applied.(map[string]any)
	stored, stillGrouped := found.(map[string]any)
	if name != "custom_fields" || !grouped || !stillGrouped {
		return reflect.DeepEqual(found, applied)
	}
	for key, value := range filled {
		if current, known := stored[key]; !known || !reflect.DeepEqual(current, value) {
			return false
		}
	}
	return true
}

func seed(ctx context.Context, entity *record.Entity, request *provisioning.Request) (*provisioning.Outcome, error) {
	var values map[string]any
	if err := payload.Decode(request.Data, &values); err != nil {
		return nil, err
	}
	base, named := values[request.Unique].(string)
	for attempt := 1; ; attempt++ {
		id, err := create(ctx, entity, values)
		if err == nil {
			return identified(provisioning.Created, id, values)
		}
		if !named || !slices.Contains(uniqueConflicts, fault.From(err).Code) {
			return nil, err
		}
		switch {
		case request.Conflict == provisioning.Adopt:
			adopted, missing := adopt(ctx, entity, request.Unique, base, values)
			if missing != nil || adopted != nil {
				return adopted, missing
			}
			return nil, err
		case request.Conflict != provisioning.Suffix || attempt >= provisioning.MostSuffixes:
			return nil, err
		}
		values[request.Unique] = provisioning.Suffixed(base, attempt+1)
	}
}

func create(ctx context.Context, entity *record.Entity, values map[string]any) (string, error) {
	written, err := payload.Encode(values)
	if err != nil {
		return "", err
	}
	input, err := records.ReadBody(entity, written)
	if err != nil {
		return "", err
	}
	return records.Create(ctx, entity, input)
}

func adopt(ctx context.Context, entity *record.Entity, field, base string, wanted map[string]any) (*provisioning.Outcome, error) {
	ids, _, err := query.List(ctx, entity, &query.Query{Filter: query.Where(field, query.Eq, base), Archived: query.WithArchived, Limit: 1})
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	current, err := snapshot(ctx, entity, ids[0])
	if err != nil {
		return nil, err
	}
	values := map[string]any{}
	for name := range wanted {
		if value, known := current[name]; known {
			values[name] = value
		}
	}
	return identified(provisioning.Adopted, ids[0], values)
}
