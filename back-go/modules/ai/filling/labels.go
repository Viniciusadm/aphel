package filling

import (
	"context"

	"aphel/fields"
	"aphel/module"
	"aphel/record"
)

type labels struct {
	locale   string
	registry *record.Registry
	sets     map[string]*fields.Set
}

func newLabels(ctx context.Context) (*labels, error) {
	registry, err := module.Registry(ctx)
	return &labels{localeOf(ctx), registry, map[string]*fields.Set{}}, err
}

func (l *labels) entity(kind string) string {
	if entity := l.registry.Find(kind); entity != nil {
		return entity.Plural(l.locale)
	}
	return kind
}

func (l *labels) required(ctx context.Context, kind, key string) (string, error) {
	set, loaded := l.sets[kind]
	if !loaded {
		_, found, err := fieldsOf(ctx, kind)
		if err != nil {
			return "", err
		}
		set, l.sets[kind] = found, found
	}
	if set != nil {
		if known := set.Active(key); known != nil {
			return labelOf(known, l.locale), nil
		}
	}
	return key, nil
}

func (l *labels) field(ctx context.Context, kind, key string) string {
	label, err := l.required(ctx, kind, key)
	if err != nil {
		l.sets[kind] = nil
		return key
	}
	return label
}
