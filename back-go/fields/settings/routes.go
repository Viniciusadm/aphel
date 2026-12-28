package settings

import (
	"net/http"

	"aphel/httpapi"
)

type listParameters struct {
	Inactive *bool `query:"include_inactive"`
}

func Mount(r *httpapi.Group) {
	r.Get("/fields/{record_type}", func(w http.ResponseWriter, r *http.Request) error {
		given, err := httpapi.Query[listParameters](r)
		if err != nil {
			return err
		}
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		found, err := list(r.Context(), r.PathValue("record_type"), given.Inactive != nil && *given.Inactive)
		if err != nil {
			return err
		}
		return httpapi.Paginate(w, page, found)
	})
	r.Get("/fields/{record_type}/schema", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(SchemaOf(r.Context(), r.PathValue("record_type")))
	})
	r.Post("/fields/{record_type}", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[CreateRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(create(r.Context(), r.PathValue("record_type"), request))
	})
	r.Put("/fields/{record_type}/order", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[OrderRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(arrange(r.Context(), r.PathValue("record_type"), request))
	})
	r.Patch("/fields/{record_type}/{field_id}", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[UpdateRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(update(r.Context(), r.PathValue("record_type"), r.PathValue("field_id"), expected, request))
	})
	r.Post("/fields/{record_type}/{field_id}/deactivate", switching(false))
	r.Post("/fields/{record_type}/{field_id}/activate", switching(true))
	optionRoutes(r)
	permissionRoutes(r)
}

func switching(active bool) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(activate(r.Context(), r.PathValue("record_type"), r.PathValue("field_id"), active))
	}
}

func optionRoutes(r *httpapi.Group) {
	r.Post("/fields/{record_type}/{field_id}/options", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[OptionRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(addOption(r.Context(), r.PathValue("record_type"), r.PathValue("field_id"), request))
	})
	r.Put("/fields/{record_type}/{field_id}/options/order", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[OrderRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(arrangeOptions(r.Context(), r.PathValue("record_type"), r.PathValue("field_id"), request))
	})
	r.Patch("/fields/{record_type}/{field_id}/options/{option_id}", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[UpdateOptionRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(changeOption(r.Context(), r.PathValue("record_type"), r.PathValue("field_id"),
			r.PathValue("option_id"), expected, request))
	})
}

func permissionRoutes(r *httpapi.Group) {
	r.Get("/field-permissions/{record_type}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(matrixOf(r.Context(), r.PathValue("record_type")))
	})
	r.Put("/field-permissions/{record_type}", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[PermissionsRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(savePermissions(r.Context(), r.PathValue("record_type"), expected, request))
	})
}
