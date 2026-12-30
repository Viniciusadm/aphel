package business_calendar

import (
	"net/http"

	"aphel/access"
	"aphel/contracts/calendar"
	"aphel/contracts/configuration"
	"aphel/httpapi"
	"aphel/module"
)

const canManage access.Permission = "settings.manage"

var Module = module.Module{
	Key:         "business_calendar",
	Name:        "Business calendars",
	Description: "Working hours and closed days of the organization and its teams, used to count business time",
	Routes:      routes,
	Tables:      []string{"business_calendars", "business_calendar_closures", "business_calendar_teams"},
	Extensions: []any{
		calendar.BusinessCalendars(calendars{}), configuration.Section(section{}),
		&configuration.References{Kind: reference, PackageKeys: packageKeys, Keys: referenceKeys},
	},
	Migrations: []module.Migration{{Version: 1, Description: "create business calendars", File: "0001_create_business_calendars.sql"}},
}

func routes(r *httpapi.Group) {
	r.Get("/business-calendars", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(list(r.Context()))
	})
	r.Post("/business-calendars", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[saveRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(create(r.Context(), &request))
	})
	r.Get("/business-calendars/{calendar_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(get(r.Context(), r.PathValue("calendar_id")))
	})
	r.Patch("/business-calendars/{calendar_id}", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[saveRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(update(r.Context(), r.PathValue("calendar_id"), &request, expected))
	})
	r.Delete("/business-calendars/{calendar_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, remove(r.Context(), r.PathValue("calendar_id")))
	})
}
