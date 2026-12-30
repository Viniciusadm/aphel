package sharing

import (
	"net/http"

	"aphel/httpapi"
)

func Mount(r *httpapi.Group) {
	r.Get("/records/{record_type}/{record_id}/shares", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(list(r.Context(), r.PathValue("record_type"), r.PathValue("record_id")))
	})
	r.Post("/records/{record_type}/{record_id}/shares", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[CreateRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(create(r.Context(), r.PathValue("record_type"), r.PathValue("record_id"), request, httpapi.UserAgent(r)))
	})
	r.Patch("/records/{record_type}/{record_id}/shares/{share_id}", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[UpdateRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(update(r.Context(), r.PathValue("record_type"), r.PathValue("record_id"), r.PathValue("share_id"),
			expected, request, httpapi.UserAgent(r)))
	})
	r.Delete("/records/{record_type}/{record_id}/shares/{share_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, remove(r.Context(), r.PathValue("record_type"), r.PathValue("record_id"), r.PathValue("share_id"), httpapi.UserAgent(r)))
	})
}
