package reports

import (
	"bytes"
	"context"
	"net/http"

	"aphel/files"
	"aphel/httpapi"
	"aphel/jobs"
	"aphel/module"
	"aphel/objects/settings"
	"aphel/query"
)

var Module = module.Module{
	Key:         "reports",
	Name:        "Reports",
	Description: "Saved entity reports, exports and e-mail schedules",
	Tables:      []string{"report_deliveries", "report_schedule_recipients", "report_schedules", "reports"},
	Routes:      routes,
	Jobs:        map[string]jobs.Handler{dispatchJob: dispatch, deliverJob: deliver},
	Schedules:   []jobs.Schedule{{Kind: dispatchJob, Cron: "0 */5 * * * *", MaxAttempts: 2}},
	Extensions:  []any{settings.TypedTable("reports"), savedReport, listOperation, runOperation},
	Migrations: []module.Migration{
		{Version: 1, Description: "create reports", File: "0001_create_reports.sql"},
		{Version: 2, Description: "create report schedules", File: "0002_create_report_schedules.sql"},
		{Version: 3, Description: "create report schedule recipients", File: "0003_create_report_schedule_recipients.sql"},
		{Version: 4, Description: "create report deliveries", File: "0004_create_report_deliveries.sql"},
	},
}

func routes(r *httpapi.Group) {
	const one, planned, id = "/reports/{report_id}", "/reports/{report_id}/schedules/{schedule_id}", "report_id"
	r.Get("/reports", answerList)
	r.Post("/reports", httpapi.Taking(http.StatusCreated, create))
	r.Get("/reports/entities", httpapi.Listing(entities))
	r.Get(one, httpapi.Finding(id, show))
	r.Patch(one, httpapi.Revising(id, update))
	r.Delete(one, httpapi.Removing(id, remove))
	r.Post(one+"/run", httpapi.Changing(http.StatusOK, id, func(ctx context.Context, id string, by overrides) (*query.Aggregated, error) {
		_, result, err := run(ctx, id, &by)
		return result, err
	}))
	r.Get(one+"/export", answerExport)
	r.Get(one+"/schedules", func(w http.ResponseWriter, r *http.Request) error {
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		found, err := listSchedules(r.Context(), r.PathValue(id))
		if err != nil {
			return err
		}
		return httpapi.Paginate(w, page, found)
	})
	r.Post(one+"/schedules", httpapi.Changing(http.StatusCreated, id, addSchedule))
	r.Patch(planned, answerChange)
	r.Delete(planned, func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, dropSchedule(r.Context(), r.PathValue(id), r.PathValue("schedule_id")))
	})
	r.Get(planned+"/deliveries", func(w http.ResponseWriter, r *http.Request) error {
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		found, total, err := listDeliveries(r.Context(), r.PathValue(id), r.PathValue("schedule_id"), page)
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, page, total, found)
	})
}

type listing struct {
	RecordType *string `json:"record_type" query:"record_type"`
}

func answerList(w http.ResponseWriter, r *http.Request) error {
	page, err := httpapi.Pagination(r)
	if err != nil {
		return err
	}
	wanted, err := httpapi.CheckedQuery[listing](r)
	if err != nil {
		return err
	}
	found, err := list(r.Context(), wanted.RecordType)
	if err != nil {
		return err
	}
	return httpapi.Paginate(w, page, found)
}

func answerChange(w http.ResponseWriter, r *http.Request) error {
	expected, err := httpapi.ExpectedVersion(r)
	if err != nil {
		return err
	}
	request, err := httpapi.Body[updateSchedule](w, r)
	if err != nil {
		return err
	}
	return httpapi.Respond(w, http.StatusOK)(changeSchedule(r.Context(), r.PathValue("report_id"), r.PathValue("schedule_id"), expected, &request))
}

type exportQuery struct {
	Format  string  `query:"format"`
	Preset  *string `query:"preset"`
	From    *string `query:"from"`
	To      *string `query:"to"`
	Compare *bool   `query:"compare_to_previous"`
}

func answerExport(w http.ResponseWriter, r *http.Request) error {
	wanted, err := httpapi.CheckedQuery[exportQuery](r)
	if err != nil {
		return err
	}
	file, err := export(r.Context(), r.PathValue("report_id"), wanted.Format, &overrides{Preset: wanted.Preset, From: wanted.From, To: wanted.To, Compare: wanted.Compare})
	if err != nil {
		return err
	}
	w.Header().Set("Content-Disposition", files.Disposition(file.name))
	w.Header().Set("Cache-Control", "private, no-store")
	files.Stream(w, r, file.kind, int64(len(file.content)), bytes.NewReader(file.content))
	return nil
}

type listInput struct {
	listing
	module.Window
}

type listPage struct {
	Data  []Report `json:"data"`
	Total int      `json:"total"`
}

var listOperation = module.Handle(module.Operation[listInput, listPage]{Key: "reports.list"}, module.Spec{
	Description: "Saved reports visible to the actor, ordered by name: { record_type?, page?, per_page? } -> { data, total }",
	Effect:      module.Reads,
}, func(ctx context.Context, input listInput) (listPage, error) {
	found, err := list(ctx, input.RecordType)
	offset, limit := input.Bounds()
	offset = min(offset, len(found))
	return listPage{append([]Report{}, found[offset:min(offset+limit, len(found))]...), len(found)}, err
})

type runInput struct {
	overrides
	ID string `json:"id"`
}

var runOperation = module.Handle(module.Operation[runInput, *query.Aggregated]{Key: "reports.run"}, module.Spec{
	Description: "Run a saved report with the actor's read scope and field permissions: { id, preset?, from? (YYYY-MM-DD), to?, compare_to_previous? } -> { record_type, timezone, groups, metrics, rows, totals, period, previous_period }",
	Effect:      module.Reads,
}, func(ctx context.Context, input runInput) (*query.Aggregated, error) {
	_, result, err := run(ctx, input.ID, &input.overrides)
	return result, err
})
