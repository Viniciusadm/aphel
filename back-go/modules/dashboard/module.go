package dashboard

import (
	"context"
	"net/http"

	"aphel/access"
	"aphel/contracts/configuration"
	"aphel/contracts/dashboard"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/module"
	"aphel/payload"
	"aphel/period"
)

var Module = module.Module{
	Key:         "dashboard",
	Name:        "Dashboard",
	Description: "Home dashboard: widget catalog and data, per-user layout, the organization default layout and named boards for TVs and rooms",
	Permissions: []access.Definition{{Permission: manageBoards}},
	Routes:      routes,
	Extensions: []any{
		pendingWidget, activityWidget, summaryWidget, configuration.Section(section), configuration.Section(boardsSection),
		&configuration.FragmentLayout{Section: sectionKey, Collections: []configuration.FragmentCollection{{Kind: sectionItem}}},
	},
	Migrations: []module.Migration{
		{Version: 1, Description: "create dashboard layouts", File: "0001_create_dashboard_layouts.sql"},
		{Version: 2, Description: "create dashboard default layouts", File: "0002_create_dashboard_default_layouts.sql"},
		{Version: 3, Description: "create dashboard boards", File: "0003_create_dashboard_boards.sql"},
	},
}

type dataQuery struct {
	Preset   *period.Preset `query:"period"`
	From     *string        `query:"from"`
	To       *string        `query:"to"`
	Settings *string        `query:"settings"`
	User     *string        `query:"user_id"`
	Team     *string        `query:"team_id"`
	Compare  *bool          `query:"compare_to_previous"`
}

func (q *dataQuery) request() (*dataRequest, error) {
	request := &dataRequest{
		Period: dashboard.PeriodQuery{Preset: (*string)(q.Preset), From: q.From, To: q.To}, User: q.User, Team: q.Team, Compare: q.Compare != nil && *q.Compare,
	}
	if written := httpapi.Trimmed(q.Settings); written != "" {
		if err := payload.Decode([]byte(written), &request.Settings); err != nil {
			return nil, fault.Field(invalidSettings, "settings", "must be a JSON object")
		}
	}
	return request, nil
}

func routes(r *httpapi.Group) {
	r.Get("/dashboard/widgets", func(w http.ResponseWriter, r *http.Request) error {
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		described, err := describedWidgets(r.Context())
		if err != nil {
			return err
		}
		return httpapi.Paginate(w, page, described)
	})
	r.Get("/dashboard/widgets/{key}/data", func(w http.ResponseWriter, r *http.Request) error {
		query, err := httpapi.CheckedQuery[dataQuery](r)
		if err != nil {
			return err
		}
		request, err := query.request()
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(dataOf(r.Context(), r.PathValue("key"), request))
	})
	r.Get("/dashboard/subjects", httpapi.Listing(shownSubjects))
	r.Get("/dashboard/activity", func(w http.ResponseWriter, r *http.Request) error {
		query, err := httpapi.CheckedQuery[activityQuery](r)
		if err != nil {
			return err
		}
		page, err := followedActivity(r.Context(), &query)
		if err != nil {
			return err
		}
		return httpapi.JSON(w, http.StatusOK, page)
	})
	r.Get("/dashboard/layout", httpapi.Listing(currentLayout))
	r.Put("/dashboard/layout", httpapi.Taking(http.StatusOK, saveLayout))
	r.Delete("/dashboard/layout", httpapi.Listing(resetLayout))
	const one = "/dashboard/boards/{board_id}"
	r.Get("/dashboard/boards", httpapi.Listing(listBoards))
	r.Post("/dashboard/boards", httpapi.Taking(http.StatusCreated, func(ctx context.Context, request boardRequest) (*Board, error) {
		return saveBoard(ctx, "", request)
	}))
	r.Get(one, httpapi.Finding("board_id", getBoard))
	r.Put(one, httpapi.Changing(http.StatusOK, "board_id", replaceBoard))
	r.Delete(one, httpapi.Removing("board_id", removeBoard))
	r.Get(one+"/widgets/{widget_id}/data", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(boardData(r.Context(), r.PathValue("board_id"), r.PathValue("widget_id")))
	})
}
