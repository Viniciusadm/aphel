package module

import (
	"context"
	"slices"
	"sync"
	"time"

	"aphel/access"
	"aphel/database"
	"aphel/record"
	"aphel/tenant"
)

const stateLifetime = 2 * time.Second

type State struct {
	Modules    []string
	Extension  []access.Definition
	loaded     time.Time
	registry   *record.Registry
	runtime    []any
	extensions sync.Map
}

type Runtime interface {
	Extensions(ctx context.Context, db *database.DB) ([]any, error)
}

func (s *State) Enabled(key string) bool {
	_, found := slices.BinarySearch(s.Modules, key)
	return found
}

type cache struct {
	sync.Mutex
	current *State
}

func (c *cache) usable() bool {
	return c.current != nil && time.Since(c.current.loaded) < stateLifetime
}

var states = tenant.NewLocal(func() *cache { return &cache{} })

type PermissionSource func(context.Context, *database.DB) ([]access.Definition, error)

func (a *App) State(ctx context.Context) (*State, error) {
	known, err := tenant.Hold(ctx, states, (*cache).usable)
	if err != nil {
		return nil, err
	}
	defer known.Unlock()
	if known.usable() {
		return known.current, nil
	}
	loaded, err := a.load(ctx)
	if err != nil {
		return nil, err
	}
	known.current = loaded
	return loaded, nil
}

func Changed(ctx context.Context) {
	if known, err := states.In(ctx); err == nil {
		known.Lock()
		known.current = nil
		known.Unlock()
	}
}

func (a *App) load(ctx context.Context) (*State, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	stored, err := database.All(ctx, db, database.Value[string],
		"SELECT module_key FROM installed_modules WHERE enabled ORDER BY module_key")
	if err != nil {
		return nil, err
	}
	keys := slices.Concat(a.required(), slices.DeleteFunc(stored, func(key string) bool { return !a.compiled(key) }))
	slices.Sort(keys)
	state := &State{Modules: slices.Compact(keys), loaded: time.Now()}
	for _, declared := range a.modules {
		for _, extension := range declared.Extensions {
			source, ok := extension.(PermissionSource)
			if !ok {
				continue
			}
			definitions, err := source(ctx, db)
			if err != nil {
				return nil, err
			}
			state.Extension = append(state.Extension, definitions...)
		}
	}
	sources, err := extensionsIn[Runtime](a, state)
	if err != nil {
		return nil, err
	}
	for _, source := range sources {
		added, err := source.Extensions(ctx, db)
		if err != nil {
			return nil, err
		}
		state.runtime = append(state.runtime, added...)
	}
	state.extensions.Clear()
	state.registry, err = a.view(ctx, state)
	return state, err
}

func (a *App) LoadScope(ctx context.Context, userID string) (*access.Scope, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	stored, err := access.Load(ctx, db, userID)
	if err != nil || stored == nil {
		return nil, err
	}
	return a.Scope(ctx, userID, stored)
}

func (a *App) Scope(ctx context.Context, userID string, stored *access.Stored) (*access.Scope, error) {
	state, err := a.State(ctx)
	if err != nil {
		return nil, err
	}
	scope, err := stored.Scope(userID, func(permission access.Permission) bool {
		owner, declared := a.permissions[permission]
		return !declared || state.Enabled(owner)
	})
	if err != nil {
		return nil, err
	}
	scope.Modules, scope.Extension = state.Modules, state.Extension
	return scope, nil
}
