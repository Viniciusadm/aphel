package modadmin

import (
	"context"
	"net/http"

	"aphel/access"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/module"
	"aphel/payload"
	"aphel/tenant"
)

type SettingsRequest struct {
	payload.Strict
	Settings settings `json:"settings"`
}

type PurgeRequest struct {
	payload.Strict
	Confirm string `json:"confirm"`
}

type Presence struct {
	Key     string `json:"key"`
	Enabled bool   `json:"enabled"`
}

type Platform struct {
	PluginManagement bool `json:"plugin_management"`
}

func Mount(r *httpapi.Group) {
	r.Open(http.MethodGet, "/public/modules", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(presences(r.Context()))
	})
	r.Open(http.MethodGet, "/public/platform", func(w http.ResponseWriter, r *http.Request) error {
		current, err := tenant.From(r.Context())
		if err != nil {
			return err
		}
		return httpapi.Answer(w, http.StatusOK, Platform{current.ManagesPlugins()})
	})
	r.Get("/modules", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(List(r.Context()))
	})
	r.Get("/modules/{key}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(Find(r.Context(), r.PathValue("key")))
	})
	r.Post("/modules/{key}/enable", managing(Enable))
	r.Post("/modules/{key}/disable", managing(Disable))
	r.Put("/modules/{key}/settings", managingWith(func(ctx context.Context, key string, request SettingsRequest) (*View, error) {
		return Configure(ctx, key, request.Settings)
	}))
	r.Post("/modules/{key}/test-settings", managingWith(test))
	r.Get("/modules/{key}/setup-hints", managing(hints))
	r.Post("/modules/{key}/data-export", managing(ExportData))
	r.Post("/modules/{key}/data-purge", managingWith(func(ctx context.Context, key string, request PurgeRequest) (*View, error) {
		return PurgeData(ctx, key, request.Confirm)
	}))
}

func managing[T any](run func(context.Context, string) (T, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		if err := manageable(r.Context()); err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(run(r.Context(), r.PathValue("key")))
	}
}

func managingWith[B, T any](run func(context.Context, string, B) (T, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[B](w, r)
		if err != nil {
			return err
		}
		return managing(func(ctx context.Context, key string) (T, error) { return run(ctx, key, request) })(w, r)
	}
}

func manageable(ctx context.Context) error {
	current, err := tenant.From(ctx)
	if err != nil || current.ManagesPlugins() {
		return err
	}
	return fault.New(fault.Forbidden, "plugin_management_disabled",
		"module and plugin management is turned off for this organization; ask the platform operator to turn it on")
}

func presences(ctx context.Context) ([]Presence, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	state, err := app.State(ctx)
	if err != nil {
		return nil, err
	}
	found := make([]Presence, len(app.Modules()))
	for index, declared := range app.Modules() {
		found[index] = Presence{declared.Key, state.Enabled(declared.Key)}
	}
	return found, nil
}

func test(ctx context.Context, key string, request SettingsRequest) (*module.TestResult, error) {
	declared, err := configurable(ctx, key)
	if err != nil {
		return nil, err
	}
	if declared.Lifecycle.Test == nil {
		return nil, fault.New(fault.NotFound, "module_test_unsupported", "this module has no settings test")
	}
	return declared.Lifecycle.Test(ctx, request.Settings)
}

func hints(ctx context.Context, key string) ([]module.Hint, error) {
	declared, err := configurable(ctx, key)
	if err != nil {
		return nil, err
	}
	if declared.Lifecycle.Hints == nil {
		return nil, fault.New(fault.NotFound, "module_setup_unsupported", "this module has no setup hints")
	}
	return declared.Lifecycle.Hints(ctx)
}

func configurable(ctx context.Context, key string) (module.Module, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return module.Module{}, err
	}
	app, err := module.From(ctx)
	if err != nil {
		return module.Module{}, err
	}
	declared, _ := app.Module(key)
	return declared, nil
}
