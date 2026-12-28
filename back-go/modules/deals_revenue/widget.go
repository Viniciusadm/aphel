package deals_revenue

import (
	"context"

	"aphel/access"
	"aphel/contracts/crm"
	"aphel/contracts/dashboard"
	"aphel/contracts/deals"
	"aphel/contracts/money"
	"aphel/fields"
	"aphel/module"
	"aphel/query"

	"github.com/shopspring/decimal"
)

const mostRates = 1000

var measured = []string{"mrr", "arr", "tcv"}

type summary struct{}

func (summary) Summarize(ctx context.Context, view *dashboard.View, conditions []query.Filter, within *query.AggregatePeriod) (found deals.RevenueTotals, err error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return found, err
	}
	entity, err := registry.Require(crm.Deal)
	if err != nil {
		return found, err
	}
	set, err := fields.Visible(ctx, entity)
	if err != nil {
		return found, err
	}
	visible, convertible := !set.Hides(measured[0]), !set.Hides(money.RateField)
	metrics := []query.Metric{{Function: query.Count}}
	if visible {
		for _, key := range measured {
			metrics = append(metrics, query.Metric{Function: query.Sum, Field: &key})
		}
	}
	wanted := &query.Aggregate{Type: crm.Deal, Filter: query.And(view.Filters(conditions...)...), Metrics: &metrics, Period: within}
	if visible && convertible {
		wanted.Groups, wanted.Limit = []query.GroupBy{{Field: money.RateField}}, new(uint32(mostRates))
	}
	result, err := query.RunAggregate(ctx, wanted)
	if err != nil {
		return found, err
	}
	if count := result.Total(query.CountMetric); count != nil {
		found.Count = int(count.IntPart())
	}
	switch {
	case visible && convertible:
		convert(&found, result)
	case visible:
		plain(&found, result)
	}
	return found, nil
}

func plain(found *deals.RevenueTotals, result *query.Aggregated) {
	sums := make([]decimal.Decimal, len(measured))
	for index := range sums {
		if value := result.Totals.Values[index+1]; value != nil {
			sums[index] = *value
		}
	}
	found.MRR, found.ARR, found.TCV, found.Partial = &sums[0], &sums[1], &sums[2], true
}

func rateOf(row *query.Row) *decimal.Decimal {
	if len(row.Groups) == 0 || row.Groups[0].Value == nil {
		return nil
	}
	rate, err := decimal.NewFromString(*row.Groups[0].Value)
	if err != nil {
		return nil
	}
	return &rate
}

func convert(found *deals.RevenueTotals, result *query.Aggregated) {
	sums := make([]decimal.Decimal, len(measured))
	for index := range result.Rows {
		row := &result.Rows[index]
		rate := rateOf(row)
		for place := range sums {
			switch value := row.Values[place+1]; {
			case value == nil:
			case rate == nil:
				found.Partial = true
			default:
				sums[place] = sums[place].Add(value.Mul(*rate))
			}
		}
	}
	found.MRR, found.ARR, found.TCV, found.Partial = &sums[0], &sums[1], &sums[2], found.Partial || result.Truncated
}

func shown(found *deals.RevenueTotals) map[string]any {
	return map[string]any{
		"won_count": found.Count, "mrr": deals.RevenueMoney(found.MRR), "arr": deals.RevenueMoney(found.ARR), "tcv": deals.RevenueMoney(found.TCV), "partial": found.Partial,
	}
}

var widget = &dashboard.Widget{
	Key: "recurring_revenue", Title: "MRR ganho", Category: "sales", Permissions: []access.Permission{crm.ReadDeals}, Size: dashboard.Medium, Data: recurring,
}

func recurring(ctx context.Context, view *dashboard.View, _ map[string]any) (any, error) {
	if err := access.Require(ctx, crm.ReadDeals); err != nil {
		return nil, err
	}
	during := func(view *dashboard.View) (map[string]any, error) {
		found, err := summary{}.Summarize(ctx, view, []query.Filter{*query.Where("status", "eq", "won"), *query.Where("mrr", "is_not_empty", nil)}, view.Within("closed_at"))
		return shown(&found), err
	}
	data, err := during(view)
	if err != nil {
		return nil, err
	}
	data["previous"] = nil
	if view.Previous != nil {
		past := *view
		past.Period = *view.Previous
		if data["previous"], err = during(&past); err != nil {
			return nil, err
		}
	}
	data["currency"], err = dashboard.Currency(ctx)
	return data, err
}
