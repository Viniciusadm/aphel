package favorites

import (
	"context"
	"net/http"

	"aphel/access"
	"aphel/contracts/favorites"
	"aphel/httpapi"
	"aphel/module"
	"aphel/objects/settings"
	"aphel/payload"
)

var Module = module.Module{
	Key:         "favorites",
	Name:        "Favorites",
	Description: "Personal favorites: pinned records and saved views shown in the sidebar",
	Routes:      routes,
	Tables:      []string{"favorites"},
	Extensions:  append([]any{settings.TypedTable("favorites")}, operations...),
	Migrations: []module.Migration{
		{Version: 1, Description: "create favorites", File: "0001_create_favorites.sql"},
	},
}

type OrderRequest struct {
	_   payload.Strict
	IDs []string `json:"ids"`
}

func routes(r *httpapi.Group) {
	r.Get("/favorites", func(w http.ResponseWriter, r *http.Request) error {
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
	r.Post("/favorites", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[favorites.New](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(add(r.Context(), request))
	})
	r.Put("/favorites/order", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[OrderRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(reorder(r.Context(), request.IDs))
	})
	r.Delete("/favorites/{favorite_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, remove(r.Context(), r.PathValue("favorite_id")))
	})
}

func asPerson[I, O any](work func(ctx context.Context, input I) (O, error)) func(context.Context, I) (O, error) {
	return func(ctx context.Context, input I) (none O, err error) {
		if _, err := access.Person(ctx); err != nil {
			return none, err
		}
		return work(ctx, input)
	}
}

var operations = []any{
	module.Handle(favorites.List, module.Spec{
		Description: "Favorites of the acting user in display order (needs a user actor): {} -> { data }", Effect: module.Reads,
	}, asPerson(func(ctx context.Context, _ struct{}) (*favorites.Favorites, error) {
		found, err := list(ctx)
		return &favorites.Favorites{Data: found}, err
	})),
	module.Handle(favorites.Add, module.Spec{
		Description: "Add a favorite for the acting user (needs a user actor): { favorite_type: record|view, record_type?, record_id?, view_id? }",
		Effect:      module.Writes, Durable: true,
	}, asPerson(add)),
	module.Handle(favorites.Remove, module.Spec{
		Description: "Remove a favorite of the acting user (needs a user actor): { id }", Effect: module.Writes, Durable: true,
	}, asPerson(func(ctx context.Context, chosen favorites.Chosen) (*favorites.Deleted, error) {
		return &favorites.Deleted{Deleted: true}, remove(ctx, chosen.ID)
	})),
}
