package formulas

import (
	"net/http"

	contract "aphel/contracts/formulas"
	"aphel/fields/settings"
	"aphel/httpapi"
	"aphel/jobs"
	"aphel/module"
	"aphel/outbox"
)

const (
	recalculateKind = "formulas.recalculate"
	dailyKind       = "formulas.daily"
)

var Module = module.Module{
	Key:        contract.Key,
	Name:       "Formulas",
	Routes:     routes,
	Tables:     []string{"formula_daily_runs"},
	Migrations: []module.Migration{{Version: 1, Description: "create formula daily runs", File: "1870_create_formula_daily_runs.sql"}},
	Extensions: []any{settings.FormulaCheck(definitionProblems), service{}},
	Consumers:  []outbox.Consumer{{Name: recalculateKind, When: triggers, Consume: consume}},
	Jobs:       map[string]jobs.Handler{recalculateKind: recalculateType, dailyKind: daily},
	Schedules:  []jobs.Schedule{{Kind: dailyKind, Cron: "0 5 * * * *"}},
}

type catalogQuery struct {
	RecordType string `query:"record_type"`
}

func routes(r *httpapi.Group) {
	r.Post("/fields/formula/preview", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[contract.PreviewRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(preview(r.Context(), request))
	})
	r.Get("/fields/formula/catalog", func(w http.ResponseWriter, r *http.Request) error {
		query, err := httpapi.Query[catalogQuery](r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(describe(r.Context(), query.RecordType))
	})
}
