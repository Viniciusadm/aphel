package record_layouts

import (
	"net/http"

	"aphel/contracts/configuration"
	"aphel/fields"
	"aphel/httpapi"
	"aphel/module"
	"aphel/objects/settings"
)

var Module = module.Module{
	Key:    "record_layouts",
	Name:   "RecordLayouts",
	Tables: []string{"form_layouts"},
	Routes: routes,
	Extensions: []any{
		fields.Rules(required), settings.TypedTable("form_layouts"), section,
		&configuration.FragmentLayout{Section: sectionKey, Collections: []configuration.FragmentCollection{{Kind: "layout", Fields: []string{"record_type", "context"}}}},
	},
	Migrations: []module.Migration{{Version: 1, Description: "create form layouts", File: "0950_create_form_layouts.sql"}},
}

func routes(r *httpapi.Group) {
	r.Get("/layouts/{record_type}/{context}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(read(r.Context(), r.PathValue("record_type"), r.PathValue("context")))
	})
	r.Put("/layouts/{record_type}/{context}", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[SaveRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(save(r.Context(), r.PathValue("record_type"), r.PathValue("context"), request))
	})
	r.Delete("/layouts/{record_type}/{context}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, reset(r.Context(), r.PathValue("record_type"), r.PathValue("context")))
	})
}
