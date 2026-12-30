package saved_views

import (
	"context"
	"net/http"

	"aphel/access"
	"aphel/contracts/configuration"
	"aphel/contracts/favorites"
	contract "aphel/contracts/views"
	"aphel/httpapi"
	"aphel/module"
	"aphel/objects/settings"
)

var Module = module.Module{
	Key:       "saved_views",
	Name:      "SavedViews",
	Tables:    []string{"saved_views", "saved_view_user_defaults"},
	Contracts: []module.Contract{contract.Contract},
	Routes:    routes,
	Extensions: []any{
		contract.Reader(reader{}), favorites.ViewSource(favoriteViews), settings.TypedTable("saved_views"), section,
		&configuration.FragmentLayout{Section: sectionKey, Collections: []configuration.FragmentCollection{{Kind: "view", Fields: []string{"record_type", "key"}}}},
	},
	Migrations: []module.Migration{
		{Version: 1, Description: "create saved views", File: "0404_create_saved_views.sql"},
		{Version: 2, Description: "create saved view user defaults", File: "0405_create_saved_view_user_defaults.sql"},
	},
}

func routes(r *httpapi.Group) {
	r.Get("/views/{record_type}", func(w http.ResponseWriter, r *http.Request) error {
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		found, err := list(r.Context(), r.PathValue("record_type"))
		if err != nil {
			return err
		}
		start := min(page.Offset(), len(found))
		return httpapi.AnswerPage(w, page, len(found), found[start:min(start+page.Size, len(found))])
	})
	r.Post("/views/{record_type}", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[CreateRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(create(r.Context(), r.PathValue("record_type"), request))
	})
	r.Patch("/views/{record_type}/{view_id}", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[UpdateRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(update(r.Context(), r.PathValue("record_type"), r.PathValue("view_id"), expected, request))
	})
	r.Delete("/views/{record_type}/{view_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, remove(r.Context(), r.PathValue("record_type"), r.PathValue("view_id")))
	})
	r.Put("/views/{record_type}/{view_id}/default", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(setDefault(r.Context(), r.PathValue("record_type"), r.PathValue("view_id")))
	})
	r.Delete("/views/{record_type}/{view_id}/default", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, clearDefault(r.Context(), r.PathValue("record_type"), r.PathValue("view_id")))
	})
}

func opens(ctx context.Context, scope *access.Scope, kind string) (bool, error) {
	entity, enabled, err := module.EnabledEntity(ctx, kind)
	return enabled && scope.Has(entity.Read), err
}

type reader struct{}

func (reader) Visible(ctx context.Context, id string) (*contract.Snapshot, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	view, err := find(ctx, id)
	if err != nil || view == nil || !view.visibleTo(scope) {
		return nil, err
	}
	if open, err := opens(ctx, scope, view.RecordType); err != nil || !open {
		return nil, err
	}
	return &contract.Snapshot{ID: view.ID, RecordType: view.RecordType, Name: view.Name, Filter: view.Filter, Sort: view.Sort, Settings: view.Settings}, nil
}

func favoriteViews(ctx context.Context, ids []string) (map[string]favorites.View, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	found, err := headings(ctx, scope, ids)
	if err != nil {
		return nil, err
	}
	known := make(map[string]favorites.View, len(found))
	for _, view := range found {
		open, err := opens(ctx, scope, view.kind)
		if err != nil {
			return nil, err
		}
		if open {
			known[view.id] = favorites.View{RecordType: view.kind, Name: view.name}
		}
	}
	return known, nil
}
