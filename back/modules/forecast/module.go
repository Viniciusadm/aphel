package forecast

import (
	"context"
	"net/http"

	"aphel/contracts/configuration"
	"aphel/contracts/deals"
	"aphel/httpapi"
	"aphel/module"
)

var Module = module.Module{
	Key:         "forecast",
	Name:        "Forecast",
	Description: "Revenue forecast per month from open deals, with the organization method, categories and horizon",
	Requires:    []string{deals.Key},
	Tables:      []string{"forecast_settings"},
	Routes:      routes,
	Extensions:  []any{configuration.Section(section), summaryOperation, dealsOperation},
	Migrations:  []module.Migration{{Version: 1, Description: "create forecast settings", File: "0001_create_forecast_settings.sql"}},
}

func routes(r *httpapi.Group) {
	r.Get("/forecast", func(w http.ResponseWriter, r *http.Request) error {
		wanted, err := httpapi.Query[reportInput](r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(report(r.Context(), wanted))
	})
	r.Get("/forecast/deals", answerDeals)
	r.Get("/forecast/settings", httpapi.Listing(settingsOf))
	r.Patch("/forecast/settings", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[settingsRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(updateSettings(r.Context(), expected, &request))
	})
}

func answerDeals(w http.ResponseWriter, r *http.Request) error {
	page, err := httpapi.Pagination(r)
	if err != nil {
		return err
	}
	wanted, err := httpapi.CheckedQuery[dealsInput](r)
	if err != nil {
		return err
	}
	found, total, err := expected(r.Context(), &wanted, page)
	if err != nil {
		return err
	}
	return httpapi.AnswerPage(w, page, total, found)
}

type dealsPageInput struct {
	dealsInput
	module.Window
}

type dealsPage struct {
	Data  []Deal `json:"data"`
	Total int    `json:"total"`
}

var summaryOperation = module.Handle(module.Operation[reportInput, *Report]{Key: "forecast.summary"}, module.Spec{
	Description: "Revenue forecast per month from the current month, within the actor's deals.read scope: { owner_id?, team_id?, months? (at most 18) } -> { currency, timezone, from, to, probability_source, settings, months: [..], totals }",
	Effect:      module.Reads,
}, report)

var dealsOperation = module.Handle(module.Operation[dealsPageInput, dealsPage]{Key: "forecast.deals"}, module.Spec{
	Description: "Open deals expected to close in a month, largest first: { month: YYYY-MM, category?: pipeline|best_case|commit, owner_id?, team_id?, page?, per_page? } -> { data, total }",
	Effect:      module.Reads,
}, func(ctx context.Context, input dealsPageInput) (dealsPage, error) {
	offset, limit := input.Bounds()
	found, total, err := expected(ctx, &input.dealsInput, httpapi.Page{Number: offset/limit + 1, Size: limit})
	return dealsPage{append([]Deal{}, found...), total}, err
})
