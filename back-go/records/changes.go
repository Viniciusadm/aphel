package records

import (
	"aphel/change"
	"aphel/record"
	"maps"
	"reflect"
	"slices"
)

func Between(entity *record.Entity, before, after record.Values) []change.Field {
	names := maps.Clone(before)
	if names == nil {
		names = record.Values{}
	}
	maps.Copy(names, after)
	changes := []change.Field{}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		if slices.Contains(unaudited, name) || keeps(entity, name) || reflect.DeepEqual(before[name], after[name]) {
			continue
		}
		if known := entity.Field(name); known != nil && known.Sensitive {
			changes = append(changes, change.Redacted(name))
			continue
		}
		changes = append(changes, change.Field{Field: name, Old: before[name], New: after[name]})
	}
	return changes
}

func ChangesPayload(changes []change.Field) any {
	return map[string]any{"changes": append([]change.Field{}, changes...)}
}
