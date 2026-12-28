package settings

import (
	"net/http"

	"aphel/httpapi"
)

type relationshipFilter struct {
	RecordType *string `query:"record_type"`
}

func Mount(r *httpapi.Group) {
	r.Get("/custom-objects", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(list(r.Context()))
	})
	r.Post("/custom-objects", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[CreateRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(Create(r.Context(), request, nil))
	})
	r.Put("/custom-objects/order", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[OrderRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(arrange(r.Context(), request))
	})
	r.Get("/custom-objects/{key}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(get(r.Context(), r.PathValue("key")))
	})
	r.Patch("/custom-objects/{key}", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[UpdateRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(update(r.Context(), r.PathValue("key"), expected, request))
	})
	r.Delete("/custom-objects/{key}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, remove(r.Context(), r.PathValue("key")))
	})
	relationshipRoutes(r)
}

func relationshipRoutes(r *httpapi.Group) {
	r.Get("/relationships", func(w http.ResponseWriter, r *http.Request) error {
		filter, err := httpapi.Query[relationshipFilter](r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(listRelationships(r.Context(), filter.RecordType))
	})
	r.Post("/relationships", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[RelationshipRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(createRelationship(r.Context(), request))
	})
	r.Patch("/relationships/{key}", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[RelationshipChange](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(updateRelationship(r.Context(), r.PathValue("key"), expected, request))
	})
	r.Delete("/relationships/{key}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, removeRelationship(r.Context(), r.PathValue("key")))
	})
}
