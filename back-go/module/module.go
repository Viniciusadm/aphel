package module

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/jobs"
	"aphel/outbox"
	"aphel/record"
)

const CodeDisabled = "module_disabled"

type Module struct {
	Key         string
	Name        string
	Description string
	Required    bool
	Requires    []string
	After       []string
	Permissions []access.Definition
	Entities    []*record.Entity
	Routes      func(*httpapi.Group)
	Jobs        map[string]jobs.Handler
	Schedules   []jobs.Schedule
	Consumers   []outbox.Consumer
	Extensions  []any
	Public      []change.PublicEvent

	Version          string
	Events           []Event
	PermissionLabels []PermissionLabel
	Settings         []Setting
	Tables           []string
	Migrations       []Migration
	Lifecycle        Lifecycle
}

type App struct {
	modules     []Module
	catalog     []access.Definition
	permissions map[access.Permission]string
	entities    map[string]owned
}

type owned struct {
	entity *record.Entity
	module string
}

func NewApp(declared ...Module) (*App, error) {
	modules, err := inOrder(declared)
	if err != nil {
		return nil, err
	}
	app := &App{modules: modules, permissions: map[access.Permission]string{}, entities: map[string]owned{}}
	for _, declared := range modules {
		for _, definition := range declared.Permissions {
			if !definition.Permission.Valid() || app.permissions[definition.Permission] != "" {
				return nil, fmt.Errorf("module %s: permission %q is invalid or repeated", declared.Key, definition.Permission)
			}
			app.permissions[definition.Permission] = declared.Key
			definition.Level = cmp.Or(definition.Level, definition.Permission.Level())
			app.catalog = append(app.catalog, definition)
		}
		for _, entity := range declared.Entities {
			if app.entities[entity.Type].entity != nil {
				return nil, fmt.Errorf("module %s: record type %q is repeated", declared.Key, entity.Type)
			}
			app.entities[entity.Type] = owned{entity, declared.Key}
		}
	}
	return app, nil
}

func (a *App) Catalog() []access.Definition { return a.catalog }

func (a *App) Owner(permission access.Permission) string { return a.permissions[permission] }

type contextKey struct{}

func With(ctx context.Context, app *App) context.Context {
	return context.WithValue(ctx, contextKey{}, app)
}

func From(ctx context.Context) (*App, error) {
	app, ok := ctx.Value(contextKey{}).(*App)
	if !ok {
		return nil, fault.New(fault.Internal, "", "no application in this context")
	}
	return app, nil
}

func (a *App) Entity(kind string) (*record.Entity, bool) {
	found, ok := a.entities[kind]
	return found.entity, ok
}

func EnabledEntity(ctx context.Context, kind string) (*record.Entity, bool, error) {
	app, err := From(ctx)
	if err != nil {
		return nil, false, err
	}
	found, ok := app.entities[kind]
	if !ok {
		return nil, false, nil
	}
	state, err := app.State(ctx)
	if err != nil {
		return nil, false, err
	}
	return found.entity, state.Enabled(found.module), nil
}

func Extensions[T any](ctx context.Context) ([]T, error) {
	app, err := From(ctx)
	if err != nil {
		return nil, err
	}
	state, err := app.State(ctx)
	if err != nil {
		return nil, err
	}
	var found []T
	for _, declared := range app.modules {
		if !state.Enabled(declared.Key) {
			continue
		}
		for _, extension := range declared.Extensions {
			if matched, ok := extension.(T); ok {
				found = append(found, matched)
			}
		}
	}
	return found, nil
}

func (a *App) required() []string {
	var keys []string
	for _, declared := range a.modules {
		if declared.Required {
			keys = append(keys, declared.Key)
		}
	}
	return keys
}

func (a *App) compiled(key string) bool {
	return slices.ContainsFunc(a.modules, func(declared Module) bool { return declared.Key == key })
}

func (a *App) Mount(routes *httpapi.Group) {
	for _, declared := range a.modules {
		if declared.Routes != nil {
			declared.Routes(routes.Through(a.gate(declared)))
		}
	}
}

func (a *App) gate(declared Module) httpapi.Guard {
	return func(next httpapi.Handler) httpapi.Handler {
		if declared.Required {
			return next
		}
		return func(w http.ResponseWriter, r *http.Request) error {
			state, err := a.State(r.Context())
			if err != nil {
				return err
			}
			if !state.Enabled(declared.Key) {
				return fault.New(fault.NotFound, CodeDisabled, "this module is disabled")
			}
			return next(w, r)
		}
	}
}

func (a *App) Custom(kind string) bool {
	owner, entity, split := strings.Cut(kind, ".")
	return split && objectKey(owner) && objectKey(entity) && !a.compiled(owner)
}

const longestObjectKey = 40

var objectKeyShape = regexp.MustCompile(`^[a-z]+(_[a-z]+)*$`)

func objectKey(text string) bool {
	return len(text) <= longestObjectKey && objectKeyShape.MatchString(text)
}
