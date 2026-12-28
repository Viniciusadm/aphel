package configuration

import (
	"context"

	"aphel/clock"
)

type Index struct {
	keys map[string]map[string]string
	ids  map[string]map[string]string
}

func LoadIndex(ctx context.Context, kinds ...string) (*Index, error) {
	index := &Index{map[string]map[string]string{}, map[string]map[string]string{}}
	for _, kind := range kinds {
		if index.keys[kind] != nil {
			continue
		}
		keys, err := ReferenceKeys(ctx, kind)
		if err != nil {
			return nil, err
		}
		index.keys[kind], index.ids[kind] = keys, make(map[string]string, len(keys))
		for id, key := range keys {
			index.ids[kind][key] = id
		}
	}
	return index, nil
}

func (i *Index) Key(kind, id string) string {
	known, _ := clock.ParseID(id)
	return i.keys[kind][known]
}

func (i *Index) KeyOr(kind, id string) string {
	if key := i.Key(kind, id); key != "" {
		return key
	}
	return id
}

func (i *Index) ID(kind, key string) string { return i.ids[kind][key] }

func (i *Index) Resolve(run *Run, kind, key string) string {
	if id := run.Applied.Resolved(kind, key); id != "" {
		return id
	}
	return i.ID(kind, key)
}

type KnownKeys struct {
	index    *Index
	declared map[string]map[string]bool
}

func (i *Index) With(ctx context.Context, whole *Package) (*KnownKeys, error) {
	known := &KnownKeys{i, map[string]map[string]bool{}}
	for kind := range i.keys {
		declared, err := PackageReferenceKeys(ctx, whole, kind)
		if err != nil {
			return nil, err
		}
		known.declared[kind] = declared
	}
	return known, nil
}

func (k *KnownKeys) Holds(kind, key string) bool {
	return k.declared[kind][key] || k.index.ID(kind, key) != ""
}
