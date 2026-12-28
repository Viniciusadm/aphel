package site

import (
	"context"
	"maps"
	"slices"
	"time"

	"aphel/access"
	"aphel/module"
	"aphel/modules/site/blocks"
)

func at(value any, names ...string) any {
	for _, name := range names {
		members, _ := value.(object)
		value = members[name]
	}
	return value
}

func textAt(value any, names ...string) string {
	written, _ := at(value, names...).(string)
	return written
}

func listAt(value any, names ...string) []any {
	items, _ := at(value, names...).([]any)
	return items
}

func sortedKeys[V any](values map[string]V) []string { return slices.Sorted(maps.Keys(values)) }

func plain(value any) (any, error) {
	written, err := blocks.Encode(value)
	if err != nil {
		return nil, err
	}
	return blocks.Decode(written)
}

func plainObject(value any) (object, error) {
	converted, err := plain(value)
	members, _ := converted.(object)
	return members, err
}

func parsed(written string) any {
	value, err := blocks.Decode(written)
	if err != nil {
		return nil
	}
	return value
}

func secondsText(moment time.Time) string { return moment.UTC().Format("2006-01-02T15:04:05Z") }

func asSite(ctx context.Context) context.Context {
	return access.With(ctx, access.System().ActingAs("site", "public"))
}

func asSystem(ctx context.Context) context.Context { return access.With(ctx, access.System()) }

func enabled(ctx context.Context, key string) (bool, error) {
	app, err := module.From(ctx)
	if err != nil {
		return false, err
	}
	state, err := app.State(ctx)
	if err != nil {
		return false, err
	}
	return state.Enabled(key), nil
}
