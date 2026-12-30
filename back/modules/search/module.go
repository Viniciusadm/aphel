package search

import (
	"net/http"

	"aphel/httpapi"
	"aphel/jobs"
	"aphel/module"
	"aphel/objects/settings"
	"aphel/outbox"
)

var Module = module.Module{
	Key:        "search",
	Name:       "Search",
	Routes:     routes,
	Tables:     []string{indexTable, "search_index_terms"},
	Extensions: []any{settings.TypedTable(indexTable), maintenance{}, finder{}, reindexCommand},
	Consumers:  []outbox.Consumer{{Name: "search.index", When: listens, Consume: consume}},
	Jobs:       map[string]jobs.Handler{reindexKind: reindex},
	Migrations: []module.Migration{
		{Version: 1, Description: "create search index", File: "1510_create_search_index.sql"},
		{Version: 2, Description: "create search index terms", File: "1511_create_search_index_terms.sql"},
	},
}

type searchQuery struct {
	Q     string  `query:"q"`
	Types *string `query:"types"`
	Limit *uint32 `query:"limit"`
}

func routes(r *httpapi.Group) {
	r.Get("/search", func(w http.ResponseWriter, r *http.Request) error {
		query, err := httpapi.Query[searchQuery](r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(find(r.Context(), query))
	})
}
