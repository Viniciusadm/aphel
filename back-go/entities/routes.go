package entities

import (
	"encoding/json"
	"net/http"

	"aphel/access"
	"aphel/httpapi"
	"aphel/module"
	"aphel/query"
	"aphel/record"
	"aphel/records"
)

type opened func(w http.ResponseWriter, r *http.Request, entity *record.Entity, id string) error

func find(r *http.Request) (*record.Entity, error) {
	registry, err := module.Registry(r.Context())
	if err != nil {
		return nil, err
	}
	return registry.Require(r.PathValue("entity"))
}

func onRecord(handle opened) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := httpapi.PathID(r, "id")
		if err != nil {
			return err
		}
		entity, err := find(r)
		if err != nil {
			return err
		}
		return handle(w, r, entity, id)
	}
}

func Mount(r *httpapi.Group) {
	r.Get("/entities", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(list(r.Context()))
	})
	r.Get("/entities/{entity}/fields/{field}/options", answerOptions)
	r.Post("/aggregates", aggregate)
	r.Get("/aggregates/{record_type}/schema", describeAggregate)
	r.Get("/entities/{entity}/records", listRecords)
	r.Post("/entities/{entity}/records", createRecord)
	r.Get("/entities/{entity}/records/{id}", onRecord(readRecord))
	r.Get("/entities/{entity}/records/{id}/access", onRecord(describeAccess))
	r.Patch("/entities/{entity}/records/{id}", updateRecord)
	r.Delete("/entities/{entity}/records/{id}", onRecord(func(w http.ResponseWriter, r *http.Request, entity *record.Entity, id string) error {
		return httpapi.Done(w, records.Delete(r.Context(), entity, id))
	}))
}

func listRecords(w http.ResponseWriter, r *http.Request) error {
	wanted, page, err := query.FromRequest(r)
	if err != nil {
		return err
	}
	entity, err := find(r)
	if err != nil {
		return err
	}
	ids, total, err := query.List(r.Context(), entity, wanted)
	if err != nil {
		return err
	}
	items, err := records.Listed(r.Context(), entity, ids)
	if err != nil {
		return err
	}
	return httpapi.AnswerPage(w, page, total, items)
}

func createRecord(w http.ResponseWriter, r *http.Request) error {
	content, err := httpapi.Body[json.RawMessage](w, r)
	if err != nil {
		return err
	}
	entity, err := find(r)
	if err != nil {
		return err
	}
	input, err := records.ReadBody(entity, content)
	if err != nil {
		return err
	}
	id, err := records.Create(r.Context(), entity, input)
	if err != nil {
		return err
	}
	item, err := records.Load(r.Context(), entity, id)
	if err == nil && item == nil {
		item = record.Values{"id": id, "record_type": entity.Type}
	}
	return httpapi.Respond(w, http.StatusCreated)(item, err)
}

func readRecord(w http.ResponseWriter, r *http.Request, entity *record.Entity, id string) error {
	item, err := records.Load(r.Context(), entity, id)
	if err == nil && item == nil {
		err = records.Missing()
	}
	return httpapi.Respond(w, http.StatusOK)(item, err)
}

type Accessible struct {
	Exists   bool `json:"exists"`
	Readable bool `json:"readable"`
}

func describeAccess(w http.ResponseWriter, r *http.Request, entity *record.Entity, id string) error {
	if err := access.Require(r.Context(), entity.Read); err != nil {
		return err
	}
	item, err := records.Load(r.Context(), entity, id)
	if err != nil {
		return err
	}
	known := Accessible{item != nil, item != nil}
	if item == nil {
		found, err := records.Load(access.With(r.Context(), access.System()), entity, id)
		if err != nil {
			return err
		}
		known.Exists = found != nil
	}
	return httpapi.Answer(w, http.StatusOK, known)
}

func updateRecord(w http.ResponseWriter, r *http.Request) error {
	id, err := httpapi.PathID(r, "id")
	if err != nil {
		return err
	}
	expected, err := httpapi.ExpectedVersion(r)
	if err != nil {
		return err
	}
	content, err := httpapi.Body[json.RawMessage](w, r)
	if err != nil {
		return err
	}
	entity, err := find(r)
	if err != nil {
		return err
	}
	input, err := records.ReadBody(entity, content)
	if err != nil {
		return err
	}
	if expected != nil {
		input.Expected = expected
	}
	if err := records.Update(r.Context(), entity, id, input); err != nil {
		if expected != nil && records.IsMissing(entity, err) {
			return records.Missing()
		}
		return err
	}
	item, err := records.Load(r.Context(), entity, id)
	if err == nil && item == nil {
		item = record.Values{"id": id, "record_type": entity.Type}
		if expected != nil {
			item["entity"] = entity.Name()
		}
	}
	return httpapi.Respond(w, http.StatusOK)(item, err)
}
