package automations

import (
	"net/http"

	"aphel/httpapi"
)

func routes(r *httpapi.Group) {
	r.Get("/automations", func(w http.ResponseWriter, r *http.Request) error {
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		wanted, err := httpapi.CheckedQuery[listQuery](r)
		if err != nil {
			return err
		}
		found, total, err := list(r.Context(), wanted, page)
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, page, total, found)
	})
	r.Post("/automations", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[createRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(create(r.Context(), request))
	})
	r.Get("/automations/catalog", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(catalog(r.Context()))
	})
	r.Get("/automations/{automation_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(get(r.Context(), r.PathValue("automation_id")))
	})
	r.Patch("/automations/{automation_id}", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[updateRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(update(r.Context(), r.PathValue("automation_id"), request, expected))
	})
	r.Delete("/automations/{automation_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, remove(r.Context(), r.PathValue("automation_id")))
	})
	r.Post("/automations/{automation_id}/publish", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(publish(r.Context(), r.PathValue("automation_id"), expected))
	})
	r.Post("/automations/{automation_id}/pause", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(pause(r.Context(), r.PathValue("automation_id")))
	})
	r.Post("/automations/{automation_id}/activate", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(activate(r.Context(), r.PathValue("automation_id")))
	})
	runRoutes(r)
}

func runRoutes(r *httpapi.Group) {
	r.Post("/automations/{automation_id}/dry-run", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[dryRunRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(tryOut(r.Context(), r.PathValue("automation_id"), request))
	})
	r.Post("/automations/{automation_id}/run", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[runRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusAccepted)(runNow(r.Context(), r.PathValue("automation_id"), request.RecordID))
	})
	r.Get("/automations/{automation_id}/versions", func(w http.ResponseWriter, r *http.Request) error {
		current, err := get(r.Context(), r.PathValue("automation_id"))
		if err != nil {
			return err
		}
		found, err := versionsOf(r.Context(), current.ID)
		return httpapi.Respond(w, http.StatusOK)(append([]version{}, found...), err)
	})
	r.Get("/automations/{automation_id}/runs", func(w http.ResponseWriter, r *http.Request) error {
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		wanted, err := httpapi.CheckedQuery[runQuery](r)
		if err != nil {
			return err
		}
		found, total, err := runsOf(r.Context(), r.PathValue("automation_id"), wanted, page)
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, page, total, found)
	})
	r.Get("/automations/{automation_id}/runs/{run_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(detailsOf(r.Context(), r.PathValue("automation_id"), r.PathValue("run_id")))
	})
}
