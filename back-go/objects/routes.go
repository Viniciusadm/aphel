package objects

import (
	"context"
	"net/http"

	"aphel/clock"
	"aphel/httpapi"
	"aphel/payload"
	"aphel/query"
	"aphel/record"
	"aphel/records"
)

type CustomRecordRequest struct {
	Owner     payload.Optional[string] `json:"owner_id"`
	Custom    *record.Values           `json:"custom_fields"`
	Relations *record.Values           `json:"relations"`
}

func (r *CustomRecordRequest) input(entity *record.Entity) *records.Input {
	input := &records.Input{Values: record.Values{}, Custom: record.Values{}}
	if r.Owner.Set && entity.OwnerColumn != "" {
		input.Values[ownerField] = nil
		if r.Owner.Value != nil {
			input.Values[ownerField] = *r.Owner.Value
		}
	}
	if r.Custom != nil {
		input.Custom = *r.Custom
	}
	if r.Relations != nil {
		input.Links = *r.Relations
	}
	return input
}

type opening func(w http.ResponseWriter, r *http.Request, object *Object, entity *record.Entity) error

func onObject(handle opening) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		object, entity, err := opened(r.Context(), r)
		if err != nil {
			return err
		}
		return handle(w, r, object, entity)
	}
}

func Mount(r *httpapi.Group) {
	r.Get("/objects", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(listVisible(r.Context()))
	})
	r.Get("/objects/{key}/schema", func(w http.ResponseWriter, r *http.Request) error {
		object, entity, err := declared(r.Context(), r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(describe(r.Context(), object, entity))
	})
	r.Get("/objects/{key}/records", listRecords)
	r.Post("/objects/{key}/records", createRecord)
	r.Get("/objects/{key}/records/{record_id}", onObject(func(w http.ResponseWriter, r *http.Request, _ *Object, entity *record.Entity) error {
		return httpapi.Respond(w, http.StatusOK)(read(r.Context(), entity, r.PathValue("record_id")))
	}))
	r.Patch("/objects/{key}/records/{record_id}", updateRecord)
	r.Delete("/objects/{key}/records/{record_id}", onObject(func(w http.ResponseWriter, r *http.Request, _ *Object, entity *record.Entity) error {
		return httpapi.Done(w, records.Delete(r.Context(), entity, r.PathValue("record_id")))
	}))
	r.Post("/objects/{key}/records/{record_id}/archive", archiving(true))
	r.Post("/objects/{key}/records/{record_id}/unarchive", archiving(false))
	relationRoutes(r)
}

func listRecords(w http.ResponseWriter, r *http.Request) error {
	wanted, page, err := query.FromRequest(r)
	if err != nil {
		return err
	}
	_, entity, err := opened(r.Context(), r)
	if err != nil {
		return err
	}
	ids, total, err := query.List(r.Context(), entity, wanted)
	if err != nil {
		return err
	}
	items, err := show(r.Context(), entity, ids)
	if err != nil {
		return err
	}
	return httpapi.AnswerPage(w, page, total, items)
}

func createRecord(w http.ResponseWriter, r *http.Request) error {
	request, err := httpapi.Body[CustomRecordRequest](w, r)
	if err != nil {
		return err
	}
	_, entity, err := opened(r.Context(), r)
	if err != nil {
		return err
	}
	id, err := records.Create(r.Context(), entity, request.input(entity))
	if err != nil {
		return err
	}
	return httpapi.Respond(w, http.StatusCreated)(showOne(r.Context(), entity, id))
}

func updateRecord(w http.ResponseWriter, r *http.Request) error {
	expected, err := httpapi.ExpectedVersion(r)
	if err != nil {
		return err
	}
	request, err := httpapi.Body[CustomRecordRequest](w, r)
	if err != nil {
		return err
	}
	_, entity, err := opened(r.Context(), r)
	if err != nil {
		return err
	}
	input := request.input(entity)
	input.Expected = expected
	return changed(w, r, entity, func(ctx context.Context, id string) error { return records.Update(ctx, entity, id, input) })
}

func archiving(archived bool) httpapi.Handler {
	return onObject(func(w http.ResponseWriter, r *http.Request, _ *Object, entity *record.Entity) error {
		return changed(w, r, entity, func(ctx context.Context, id string) error { return records.SetArchived(ctx, entity, id, archived) })
	})
}

func changed(w http.ResponseWriter, r *http.Request, entity *record.Entity, apply func(context.Context, string) error) error {
	if err := apply(r.Context(), r.PathValue("record_id")); err != nil {
		return err
	}
	id, _ := clock.ParseID(r.PathValue("record_id"))
	return httpapi.Respond(w, http.StatusOK)(showOne(r.Context(), entity, id))
}

type LinkRequest struct {
	ID string `json:"record_id"`
}

func relationRoutes(r *httpapi.Group) {
	r.Get("/records/{record_type}/{record_id}/relations", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(relationsOf(r.Context(), r.PathValue("record_type"), r.PathValue("record_id")))
	})
	r.Get("/records/{record_type}/{record_id}/relations/{relation}", func(w http.ResponseWriter, r *http.Request) error {
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		found, total, err := related(r.Context(), r.PathValue("record_type"), r.PathValue("record_id"), r.PathValue("relation"), page)
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, page, total, found)
	})
	r.Post("/records/{record_type}/{record_id}/relations/{relation}", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[LinkRequest](w, r)
		if err != nil {
			return err
		}
		added, err := joining(r, request.ID, add)
		return httpapi.Respond(w, http.StatusOK)(map[string]bool{"linked": added}, err)
	})
	r.Delete("/records/{record_type}/{record_id}/relations/{relation}/{target_id}", func(w http.ResponseWriter, r *http.Request) error {
		_, err := joining(r, r.PathValue("target_id"), remove)
		return httpapi.Done(w, err)
	})
}
