package tagging

import (
	"net/http"

	"aphel/httpapi"
	"aphel/module"
	"aphel/payload"
	"aphel/query"
)

var Module = module.Module{
	Key:         "tagging",
	Name:        "Tags",
	Description: "Tags of the organization and tagging of opted-in records",
	Routes:      routes,
	Tables:      []string{"tags", "taggings", "tag_vocabularies"},
	Extensions:  []any{&query.ReferenceSet{Key: "tags", Label: "Tags", Links: "taggings", ValueColumn: "tag_id", Labels: "tags"}},
	Migrations: []module.Migration{
		{Version: 1, Description: "create tags and taggings", File: "0001_create_tags.sql"},
		{Version: 2, Description: "create tag vocabularies", File: "0002_create_tag_vocabularies.sql"},
	},
}

type TagRecordRequest struct {
	_     payload.Strict
	TagID string `json:"tag_id"`
}

type listQuery struct {
	RecordType *string `query:"record_type"`
	Vocabulary *string `query:"vocabulary"`
}

type lookupQuery struct {
	RecordType string  `query:"record_type"`
	IDs        *string `query:"ids"`
}

func routes(r *httpapi.Group) {
	r.Get("/tagging", func(w http.ResponseWriter, r *http.Request) error {
		query, err := httpapi.Query[listQuery](r)
		if err != nil {
			return err
		}
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		found, err := listTags(r.Context(), pointed(query.RecordType), pointed(query.Vocabulary))
		if err != nil {
			return err
		}
		return httpapi.Paginate(w, page, found)
	})
	r.Post("/tagging", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[CreateTagRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(createTag(r.Context(), request))
	})
	r.Get("/tagging/{tag_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(findTag(r.Context(), r.PathValue("tag_id")))
	})
	r.Patch("/tagging/{tag_id}", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[UpdateTagRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(updateTag(r.Context(), r.PathValue("tag_id"), expected, request))
	})
	r.Delete("/tagging/{tag_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, deleteTag(r.Context(), r.PathValue("tag_id")))
	})
	recordRoutes(r)
	vocabularyRoutes(r)
}

func recordRoutes(r *httpapi.Group) {
	r.Get("/tagging/records", func(w http.ResponseWriter, r *http.Request) error {
		query, err := httpapi.Query[lookupQuery](r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(tagsOfRecords(r.Context(), query.RecordType, pointed(query.IDs)))
	})
	r.Get("/tagging/records/{record_type}/{record_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(recordTags(r.Context(), r.PathValue("record_type"), r.PathValue("record_id")))
	})
	r.Post("/tagging/records/{record_type}/{record_id}", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[TagRecordRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(tagRecord(r.Context(), r.PathValue("record_type"), r.PathValue("record_id"), request.TagID))
	})
	r.Delete("/tagging/records/{record_type}/{record_id}/{tag_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, untagRecord(r.Context(), r.PathValue("record_type"), r.PathValue("record_id"), r.PathValue("tag_id")))
	})
}

func vocabularyRoutes(r *httpapi.Group) {
	r.Get("/tagging/vocabularies", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(listVocabularies(r.Context()))
	})
	r.Post("/tagging/vocabularies", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[CreateVocabularyRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(createVocabulary(r.Context(), request))
	})
	r.Patch("/tagging/vocabularies/{key}", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[UpdateVocabularyRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(updateVocabulary(r.Context(), r.PathValue("key"), request))
	})
	r.Delete("/tagging/vocabularies/{key}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, deleteVocabulary(r.Context(), r.PathValue("key")))
	})
}
