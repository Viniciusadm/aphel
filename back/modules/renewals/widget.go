package renewals

import (
	"context"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/contracts/dashboard"
	"aphel/contracts/deals"
	"aphel/module"
	"aphel/period"
	"aphel/query"
)

const (
	usualWindow = 60
	usualRows   = 5
	endField    = "contract_end"
)

type ownerView struct {
	ID   string `json:"id"`
	Name string `json:"display_name"`
}

type dueView struct {
	ID          string     `json:"id"`
	Title       string     `json:"title"`
	Amount      *string    `json:"amount"`
	Currency    string     `json:"currency"`
	Stage       string     `json:"stage_name"`
	ContractEnd *clock.Day `json:"contract_end"`
	Owner       *ownerView `json:"owner"`
}

type widgetData struct {
	Currency string    `json:"currency"`
	Days     int64     `json:"days"`
	Count    int       `json:"count"`
	MRR      *string   `json:"mrr"`
	ARR      *string   `json:"arr"`
	Partial  bool      `json:"partial"`
	Items    []dueView `json:"items"`
}

var dueWidget = &dashboard.Widget{
	Key:           "renewals_due",
	Title:         "Contratos a renovar",
	Category:      "sales",
	Permissions:   []access.Permission{crm.ReadDeals},
	IgnoresPeriod: true,
	Defaults:      map[string]any{"days": usualWindow, "only_mine": false, "limit": usualRows},
	Normalize: func(settings *dashboard.Settings) {
		settings.Integer("days", usualWindow, 1, mostDays)
		settings.Boolean("only_mine", false)
		settings.Integer("limit", usualRows, 1, 20)
	},
	Data: dueData,
}

func dueData(ctx context.Context, view *dashboard.View, settings map[string]any) (any, error) {
	if err := access.Require(ctx, crm.ReadDeals); err != nil {
		return nil, err
	}
	revenue, err := module.Require[deals.RevenueSummary](ctx, "deal_revenue_unavailable", "deal revenue is not enabled")
	if err != nil {
		return nil, err
	}
	shown := &widgetData{Days: settings["days"].(int64), Items: []dueView{}}
	today := period.LocalDay(view.Now, view.Zone)
	conditions := []query.Filter{
		*query.Where("status", query.Eq, "won"), *query.Where(endField, "gte", today.Format(time.DateOnly)),
		*query.Where(endField, "lte", today.AddDate(0, 0, int(shown.Days)).Format(time.DateOnly)),
	}
	if settings["only_mine"].(bool) {
		conditions = append(conditions, *query.Where("owner_id", query.Eq, "me"))
	}
	found, err := revenue.Summarize(ctx, view, conditions, nil)
	if err != nil {
		return nil, err
	}
	shown.Count, shown.MRR, shown.ARR, shown.Partial = found.Count, deals.RevenueMoney(found.MRR), deals.RevenueMoney(found.ARR), found.Partial
	if shown.Currency, err = dashboard.Currency(ctx); err != nil || shown.Count == 0 {
		return shown, err
	}
	reader, err := reader(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := reader.Rows(ctx, &query.Query{Filter: query.And(view.Filters(conditions...)...), Sort: query.ParseSort(endField), Limit: int(settings["limit"].(int64))})
	for index := range rows {
		shown.Items = append(shown.Items, dueOf(&rows[index]))
	}
	return shown, err
}

func dueOf(row *deals.RenewalRow) dueView {
	shown := dueView{ID: row.ID, Title: row.Title, Amount: deals.RevenueMoney(row.Amount), Currency: row.Currency, Stage: row.StageName}
	if row.ContractEnd != nil {
		shown.ContractEnd = &clock.Day{Time: *row.ContractEnd}
	}
	if row.OwnerID != nil {
		shown.Owner = &ownerView{ID: *row.OwnerID}
		if row.OwnerName != nil {
			shown.Owner.Name = *row.OwnerName
		}
	}
	return shown
}
