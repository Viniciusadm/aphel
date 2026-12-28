package installer

import (
	"context"
	"net/http"

	"aphel/access"
	"aphel/change"
	"aphel/httpapi"
	"aphel/identity"
	"aphel/module"
)

type Profile struct {
	Key         string   `json:"key"`
	Name        any      `json:"name"`
	Description any      `json:"description"`
	Listed      bool     `json:"listed"`
	Required    []string `json:"required"`
	Modules     []string `json:"modules"`
}

type Selectable struct {
	Key          string           `json:"key"`
	Name         string           `json:"name"`
	Description  string           `json:"description"`
	Required     bool             `json:"required"`
	Compatible   bool             `json:"compatible"`
	Dependencies []string         `json:"dependencies"`
	Settings     []module.Setting `json:"settings_schema"`
}

type Offer struct {
	Available bool         `json:"available"`
	Modules   []Selectable `json:"modules"`
	Profiles  []Profile    `json:"profiles"`
}

type Selection struct {
	Modules  []string       `json:"modules,default"`
	Settings ModuleSettings `json:"module_settings,default"`
}

type Identity struct {
	Key      string    `json:"key"`
	Name     string    `json:"name"`
	Home     *string   `json:"home"`
	Sections []Section `json:"sections"`
}

type Configured struct {
	Blueprint *Identity `json:"blueprint"`
	Problem   *string   `json:"configuration_error"`
}

func Mount(r *httpapi.Group, gate *identity.Gate) {
	r.Open(http.MethodGet, "/installer", func(w http.ResponseWriter, r *http.Request) error {
		if err := Available(r.Context()); err != nil {
			return err
		}
		return httpapi.JSON(w, http.StatusOK, offer(gate.App))
	})
	r.Open(http.MethodPost, "/installer", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[Request](w, r)
		if err != nil {
			return err
		}
		email, err := Install(change.With(r.Context(), change.Circumstances{IP: gate.Proxies.ClientIP(r)}), request)
		if err != nil {
			return err
		}
		return gate.Admit(w, r, email, request.Password)
	})
	r.Open(http.MethodPost, "/installer/modules/validate", func(w http.ResponseWriter, r *http.Request) error {
		selection, err := httpapi.Body[Selection](w, r)
		if err != nil {
			return err
		}
		if err := Available(r.Context()); err != nil {
			return err
		}
		_, err = prepare(gate.App, selection.Modules, selection.Settings)
		return httpapi.Done(w, err)
	})
	r.Open(http.MethodPost, "/installer/restore", func(w http.ResponseWriter, r *http.Request) error {
		found, err := module.AllExtensions[Restoration](r.Context())
		if err != nil {
			return err
		}
		if len(found) == 0 {
			return module.Disabled()
		}
		return found[0](w, r)
	})
	r.Get("/blueprint", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(configured(r.Context()))
	})
	r.Post("/blueprint/configuration", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(reapply(r.Context(), gate.App))
	})
}

func offer(app *module.App) Offer {
	offered := Offer{Available: true, Modules: []Selectable{}, Profiles: Profiles(app)}
	for _, declared := range app.Modules() {
		schema := append([]module.Setting{}, declared.Settings...)
		for index := range schema {
			if schema[index].Secret() {
				schema[index].Default = nil
			}
		}
		offered.Modules = append(offered.Modules, Selectable{
			Key: declared.Key, Name: declared.Name, Description: declared.Description, Required: declared.Required,
			Compatible: true, Dependencies: append([]string{}, declared.Requires...), Settings: schema,
		})
	}
	return offered
}

func Profiles(app *module.App) []Profile {
	found := []Profile{}
	for _, one := range available(app) {
		found = append(found, Profile{
			Key: one.Key, Name: one.Name, Description: one.Description, Listed: one.Listed == nil || *one.Listed,
			Required: one.Plugins.Required, Modules: one.modules(),
		})
	}
	return found
}

func configured(ctx context.Context) (*Configured, error) {
	known, err := stored(ctx)
	if err != nil {
		return nil, err
	}
	found := &Configured{Problem: known.Problem}
	if chosen := known.blueprint(); chosen != nil {
		sections := append([]Section{}, chosen.Navigation.Sections...)
		found.Blueprint = &Identity{chosen.Key, chosen.name(), chosen.Navigation.Home, sections}
	}
	return found, nil
}

func reapply(ctx context.Context, app *module.App) (*Configured, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	known, err := stored(ctx)
	if err != nil {
		return nil, err
	}
	applyRecorded(context.WithoutCancel(ctx), app, known.blueprint())
	return configured(ctx)
}
