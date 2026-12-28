package fields

import (
	"context"
	"maps"
	"slices"
	"strings"

	"aphel/access"
	"aphel/module"
	"aphel/record"
)

type Redaction struct {
	system []string
	custom []string
	nested map[string]*Redaction
}

func (p *Policy) Redaction() *Redaction {
	return &Redaction{system: p.HiddenKeys(true), custom: p.HiddenKeys(false)}
}

func (r *Redaction) Empty() bool {
	return len(r.system) == 0 && len(r.custom) == 0 && len(r.nested) == 0
}

func RedactionFor(ctx context.Context, entity *record.Entity) (*Redaction, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	policy, err := PolicyFor(ctx, scope, entity)
	if err != nil || Unrestricted(scope) {
		return &Redaction{}, err
	}
	redaction := policy.Redaction()
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	for index := range entity.Relations {
		relation := &entity.Relations[index]
		target := registry.Find(relation.Target)
		if target == nil || len(relation.Paths) != 1 || relation.Paths[0].Kind != record.BelongsTo {
			continue
		}
		policy, err := PolicyFor(ctx, scope, target)
		if err != nil {
			return nil, err
		}
		if inner := policy.Redaction(); !inner.Empty() {
			if redaction.nested == nil {
				redaction.nested = map[string]*Redaction{}
			}
			redaction.nested[relation.Key] = inner
		}
	}
	return redaction, nil
}

func (r *Redaction) Apply(item record.Values) {
	for _, key := range r.system {
		delete(item, key)
		if base, found := strings.CutSuffix(key, "_id"); found {
			delete(item, base)
			delete(item, base+"_note")
		}
		for _, side := range []string{"_latitude", "_longitude"} {
			if base, found := strings.CutSuffix(key, side); found {
				delete(item, base)
			}
		}
	}
	if custom, ok := item[CustomPrefix].(record.Values); ok {
		maps.DeleteFunc(custom, func(key string, _ any) bool { return slices.Contains(r.custom, key) })
	}
	for key, inner := range r.nested {
		if related, ok := item[key].(record.Values); ok {
			inner.Apply(related)
		}
	}
}

func (r *Redaction) Hides(path string) bool {
	key, rest, nested := strings.Cut(path, ".")
	if key == CustomPrefix && nested {
		key, _, _ = strings.Cut(rest, ".")
		return slices.Contains(r.custom, key)
	}
	return slices.Contains(r.system, key) || slices.Contains(r.custom, key)
}
