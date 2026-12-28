package timeline

import (
	"context"
	"net/http"

	"aphel/contracts/timeline"
	"aphel/field"
	"aphel/httpapi"
	"aphel/module"
)

var Module = module.Module{
	Key:         "timeline",
	Name:        "Timeline",
	Description: "Owner-contributed record timeline",
	Contracts:   []module.Contract{timeline.Contract},
	Routes:      routes,
	Extensions:  []any{events, readPage, readKinds},
}

func text(name string) map[string]any { return map[string]any{"type": name} }

var readPage = module.Handle(timeline.Read, module.Spec{
	Description: "Owner-authorized record timeline, newest first: { record_type, record_id, cursor?, kinds?: comma-separated contributed keys, per_page? } -> { data, meta: { next_cursor } }",
	Effect:      module.Reads, AI: true, Labels: field.Localized("Record timeline", "Linha do tempo do registro"),
	Input: map[string]any{
		"type": "object",
		"properties": map[string]any{
			"record_type": text("string"), "record_id": text("string"), "cursor": text("string"), "kinds": text("string"),
			"per_page": map[string]any{"type": "integer", "minimum": 1, "maximum": largestPage},
		},
		"required": []string{"record_type", "record_id"},
	},
	Output: map[string]any{"type": "object"},
}, page)

var readKinds = module.Handle(timeline.Kinds, module.Spec{
	Description: "Available timeline kinds and localized labels: { record_type, record_id }",
	Effect:      module.Reads,
}, kindsOf)

func routes(r *httpapi.Group) {
	r.Get("/timeline", func(w http.ResponseWriter, r *http.Request) error {
		wanted, err := httpapi.CheckedQuery[timeline.Query](r)
		if err != nil {
			return err
		}
		found, err := page(r.Context(), wanted)
		if err != nil {
			return err
		}
		return httpapi.JSON(w, http.StatusOK, found)
	})
	r.Get("/timeline/kinds", func(w http.ResponseWriter, r *http.Request) error {
		wanted, err := httpapi.Query[timeline.Query](r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(kindsOf(r.Context(), wanted))
	})
}

func kindsOf(ctx context.Context, wanted timeline.Query) ([]timeline.KindView, error) {
	if _, err := authorized(ctx, wanted); err != nil {
		return nil, err
	}
	known, err := catalog(ctx)
	if err != nil {
		return nil, err
	}
	shown := make([]timeline.KindView, len(known))
	for index, kind := range known {
		shown[index] = timeline.KindView{Key: kind.Key, Labels: kind.Labels}
	}
	return shown, nil
}
