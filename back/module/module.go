package module

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"reflect"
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

func Disabled() error { return fault.New(fault.NotFound, CodeDisabled, "this module is disabled") }

type Module struct {
	Key         string
	Name        string
	Description string
	Required    bool
	Requires    []string
	After       []string
	Permissions []access.Definition
	Entities    []*record.Entity
	Extends     []record.Addition
	Routes      func(*httpapi.Group)
	Jobs        map[string]jobs.Handler
	Schedules   []jobs.Schedule
	Consumers   []outbox.Consumer
	Extensions  []any
	Public      []change.PublicEvent
	Contracts   []Contract
	Hooks       []HookInfo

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
	records     *record.Registry
}

func NewApp(declared ...Module) (*App, error) {
	modules, err := inOrder(declared)
	if err != nil {
		return nil, err
	}
	app := &App{modules: modules, permissions: map[access.Permission]string{}}
	for _, declared := range modules {
		for _, definition := range declared.Permissions {
			if !definition.Permission.Valid() || app.permissions[definition.Permission] != "" {
				return nil, fmt.Errorf("module %s: permission %q is invalid or repeated", declared.Key, definition.Permission)
			}
			app.permissions[definition.Permission] = declared.Key
			definition.Level = cmp.Or(definition.Level, definition.Permission.Level())
			app.catalog = append(app.catalog, definition)
		}
	}
	if err := cmp.Or(app.checkOperations(), app.checkContracts()); err != nil {
		return nil, err
	}
	return app, app.assemble()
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

func Extensions[T any](ctx context.Context) ([]T, error) {
	app, err := From(ctx)
	if err != nil {
		return nil, err
	}
	state, err := app.State(ctx)
	if err != nil {
		return nil, err
	}
	return extensionsIn[T](app, state)
}

func extensionsIn[T any](app *App, state *State) ([]T, error) {
	kind := reflect.TypeFor[T]()
	if known, ok := state.extensions.Load(kind); ok {
		return slices.Clone(known.([]T)), nil
	}
	var found []T
	for _, declared := range app.modules {
		if !state.Enabled(declared.Key) {
			continue
		}
		for _, extension := range declared.Extensions {
			if matched, ok := extension.(T); ok {
				found = append(found, matched)
			} else if written := reflect.TypeOf(extension); written == reflect.PointerTo(kind) || kind == reflect.PointerTo(written) {
				return nil, fault.Newf(fault.Internal, "", "the module %s declares an extension as %s, which is read as %s", declared.Key, written, kind)
			}
		}
	}
	for _, extension := range state.runtime {
		if matched, ok := extension.(T); ok {
			found = append(found, matched)
		}
	}
	state.extensions.Store(kind, found)
	return slices.Clone(found), nil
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
			declared.Routes(routes.Through(a.gate(declared, routes)))
		}
	}
}

type Takeover func(r *http.Request, module string) (httpapi.Handler, error)

func takenOver(r *http.Request, key string) (httpapi.Handler, error) {
	sources, err := Extensions[Takeover](r.Context())
	if err != nil {
		return nil, err
	}
	for _, source := range sources {
		if handler, err := source(r, key); err != nil || handler != nil {
			return handler, err
		}
	}
	return nil, nil
}

func (a *App) gate(declared Module, routes *httpapi.Group) httpapi.Guard {
	return func(next httpapi.Handler) httpapi.Handler {
		if declared.Required {
			return next
		}
		return func(w http.ResponseWriter, r *http.Request) error {
			state, err := a.State(r.Context())
			if err != nil {
				return err
			}
			if state.Enabled(declared.Key) {
				return next(w, r)
			}
			taken, err := takenOver(r, declared.Key)
			if err != nil {
				return err
			}
			if taken == nil {
				return Disabled()
			}
			return routes.Member(taken)(w, r)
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
