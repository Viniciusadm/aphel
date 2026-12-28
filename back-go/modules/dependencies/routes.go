package dependencies

import (
	"context"
	"net/http"

	"aphel/change"
	"aphel/clock"
	"aphel/httpapi"
	"aphel/payload"
	"aphel/records"
)

type recordQuery struct {
	RecordType string `query:"record_type"`
	RecordID   string `query:"record_id"`
}

type addBody struct {
	_          payload.Strict
	RecordType string `json:"record_type"`
	RecordID   string `json:"record_id"`
	TargetType string `json:"depends_on_type"`
	TargetID   string `json:"depends_on_id"`
}

type shownStage struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type shownItem struct {
	ID         string       `json:"id"`
	RecordType string       `json:"record_type"`
	RecordID   string       `json:"record_id"`
	Title      *string      `json:"title"`
	Visible    bool         `json:"visible"`
	Stage      *shownStage  `json:"stage"`
	Open       bool         `json:"open"`
	CreatedAt  clock.Moment `json:"created_at"`
}

type shownOverview struct {
	RecordType string      `json:"record_type"`
	RecordID   string      `json:"record_id"`
	DependsOn  []shownItem `json:"depends_on"`
	Dependents []shownItem `json:"dependents"`
	Open       int         `json:"open"`
}

func shown(items []linked) []shownItem {
	list := make([]shownItem, len(items))
	for index, item := range items {
		list[index] = shownItem{ID: item.ID, RecordType: item.other.Type, RecordID: item.other.ID, Visible: item.label != nil, Open: isOpen(item.stage), CreatedAt: item.CreatedAt}
		if item.label != nil {
			list[index].Title = item.label.Title
		}
		if item.stage != nil {
			list[index].Stage = &shownStage{item.stage.ID, item.stage.Name, string(item.stage.Kind)}
		}
	}
	return list
}

func show(ctx context.Context, of change.Ref) (*shownOverview, error) {
	found, err := overviewOf(ctx, of)
	if err != nil {
		return nil, err
	}
	return &shownOverview{of.Type, of.ID, shown(found.dependsOn), shown(found.dependents), found.open()}, nil
}

func routes(r *httpapi.Group) {
	r.Get("/dependencies", func(w http.ResponseWriter, r *http.Request) error {
		wanted, err := httpapi.Query[recordQuery](r)
		if err != nil {
			return err
		}
		of, err := records.Accessible(r.Context(), wanted.RecordType, wanted.RecordID, records.Reading)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(show(r.Context(), of))
	})
	r.Post("/dependencies", func(w http.ResponseWriter, r *http.Request) error {
		body, err := httpapi.Body[addBody](w, r)
		if err != nil {
			return err
		}
		of, err := records.Accessible(r.Context(), body.RecordType, body.RecordID, records.Updating)
		if err != nil {
			return err
		}
		target, err := records.Accessible(r.Context(), body.TargetType, body.TargetID, records.Reading)
		if err != nil {
			return err
		}
		if err := add(r.Context(), of, target); err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(show(r.Context(), of))
	})
	r.Delete("/dependencies/{id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, drop(r.Context(), r.PathValue("id")))
	})
}
