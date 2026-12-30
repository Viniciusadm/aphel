package outgoing

import (
	"net/http"

	"aphel/httpapi"
)

type deliveryQuery struct {
	Status *string `query:"status"`
}

func Routes(r *httpapi.Group) {
	r.Get("/webhook-endpoints", func(w http.ResponseWriter, r *http.Request) error {
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		found, err := list(r.Context())
		if err != nil {
			return err
		}
		return httpapi.Paginate(w, page, found)
	})
	r.Post("/webhook-endpoints", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[createRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(create(r.Context(), request))
	})
	r.Get("/webhook-endpoints/{endpoint_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(get(r.Context(), r.PathValue("endpoint_id")))
	})
	r.Patch("/webhook-endpoints/{endpoint_id}", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[updateRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(update(r.Context(), r.PathValue("endpoint_id"), request, expected))
	})
	r.Delete("/webhook-endpoints/{endpoint_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, remove(r.Context(), r.PathValue("endpoint_id")))
	})
	r.Post("/webhook-endpoints/{endpoint_id}/rotate-secret", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(rotate(r.Context(), r.PathValue("endpoint_id")))
	})
	r.Post("/webhook-endpoints/{endpoint_id}/test", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusCreated)(sendTest(r.Context(), r.PathValue("endpoint_id")))
	})
	r.Get("/webhook-endpoints/{endpoint_id}/deliveries", func(w http.ResponseWriter, r *http.Request) error {
		wanted, err := httpapi.CheckedQuery[deliveryQuery](r)
		if err != nil {
			return err
		}
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		found, total, err := deliveriesOf(r.Context(), r.PathValue("endpoint_id"), httpapi.Trimmed(wanted.Status), page)
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, page, total, found)
	})
	r.Get("/webhook-endpoints/{endpoint_id}/deliveries/{delivery_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(detailsOf(r.Context(), r.PathValue("endpoint_id"), r.PathValue("delivery_id")))
	})
	r.Post("/webhook-endpoints/{endpoint_id}/deliveries/{delivery_id}/redeliver", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusCreated)(redeliver(r.Context(), r.PathValue("endpoint_id"), r.PathValue("delivery_id")))
	})
}
