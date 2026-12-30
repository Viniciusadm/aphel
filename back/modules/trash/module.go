package trash

import (
	"net/http"

	"aphel/httpapi"
	"aphel/jobs"
	"aphel/module"
)

type listQuery struct {
	RecordType *string `query:"record_type"`
	Search     *string `query:"search"`
}

var Module = module.Module{
	Key:         "trash",
	Name:        "Trash",
	Description: "Deleted records: restore, permanent deletion and retention",
	Routes:      routes,
	Jobs:        map[string]jobs.Handler{purgeKind: purgeExpired},
	Schedules:   []jobs.Schedule{{Kind: purgeKind, Cron: "0 30 3 * * *", MaxAttempts: 2}},
	Migrations:  []module.Migration{{Version: 1, Description: "create trash settings", File: "0001_create_trash_settings.sql"}},
}

func routes(r *httpapi.Group) {
	r.Get("/trash", func(w http.ResponseWriter, r *http.Request) error {
		wanted, err := httpapi.CheckedQuery[listQuery](r)
		if err != nil {
			return err
		}
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		found, total, err := list(r.Context(), wanted, page)
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, page, total, found)
	})
	r.Get("/trash/types", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(kinds(r.Context()))
	})
	r.Get("/trash/settings", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(current(r.Context()))
	})
	r.Put("/trash/settings", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[settings](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(replaceSettings(r.Context(), request))
	})
	r.Post("/trash/{record_type}/{record_id}/restore", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(restore(r.Context(), r.PathValue("record_type"), r.PathValue("record_id")))
	})
	r.Delete("/trash/{record_type}/{record_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, purge(r.Context(), r.PathValue("record_type"), r.PathValue("record_id")))
	})
}
