package module

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"aphel/access"
	"aphel/record"
)

type RecordSource func(context.Context, *record.Registry) error

func (a *App) assemble() error {
	registry, err := record.NewRegistry()
	if err != nil {
		return err
	}
	for _, declared := range a.modules {
		for _, entity := range declared.Entities {
			owned := *entity
			owned.Module = declared.Key
			owned.Grants = func(permission access.Permission) bool { return a.Owner(permission) != "" }
			if err := registry.Register(&owned); err != nil {
				return fmt.Errorf("module %s: %w", declared.Key, err)
			}
		}
	}
	for _, declared := range a.modules {
		for _, addition := range declared.Extends {
			addition.Module = declared.Key
			if err := registry.Extend(addition); err != nil {
				return err
			}
		}
	}
	a.records = registry
	return registry.CheckRelations()
}

func (a *App) Records() *record.Registry { return a.records }

func (a *App) view(ctx context.Context, state *State) (*record.Registry, error) {
	var reaches []record.TeamReach
	var sources []RecordSource
	for _, declared := range a.modules {
		if !state.Enabled(declared.Key) {
			continue
		}
		for _, extension := range declared.Extensions {
			switch extension := extension.(type) {
			case record.TeamReach:
				reaches = append(reaches, extension)
			case RecordSource:
				sources = append(sources, extension)
			}
		}
	}
	registry := a.records.Seen(state.Enabled, reaches)
	for _, source := range sources {
		if err := source(ctx, registry); err != nil {
			return nil, err
		}
	}
	return registry, nil
}

type registryKey struct{}

func WithRegistry(ctx context.Context, registry *record.Registry) context.Context {
	return context.WithValue(ctx, registryKey{}, registry)
}

func Registry(ctx context.Context) (*record.Registry, error) {
	if projected, ok := ctx.Value(registryKey{}).(*record.Registry); ok {
		return projected, nil
	}
	app, err := From(ctx)
	if err != nil {
		return nil, err
	}
	state, err := app.State(ctx)
	if err != nil {
		return nil, err
	}
	return state.registry, nil
}

func RecordEvent(ctx context.Context, eventType string) bool {
	last := strings.LastIndexByte(eventType, '.')
	app, err := From(ctx)
	if last < 0 || err != nil {
		return false
	}
	prefix := eventType[:last]
	if app.Custom(prefix) || announces(app.records, prefix) {
		return true
	}
	state, err := app.State(ctx)
	return err == nil && announces(state.registry, prefix)
}

func announces(registry *record.Registry, prefix string) bool {
	return slices.ContainsFunc(registry.All(), func(entity *record.Entity) bool {
		return entity.Type == prefix || entity.Event == prefix
	})
}

func (a *App) Entity(kind string) (*record.Entity, bool) {
	found := a.records.Find(kind)
	return found, found != nil
}

func EnabledEntity(ctx context.Context, kind string) (*record.Entity, bool, error) {
	app, err := From(ctx)
	if err != nil {
		return nil, false, err
	}
	state, err := app.State(ctx)
	if err != nil {
		return nil, false, err
	}
	entity := state.registry.Find(kind)
	return entity, entity != nil && (entity.Module == "" || state.Enabled(entity.Module)), nil
}
