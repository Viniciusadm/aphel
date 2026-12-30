package deals

import (
	"context"
	"strings"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/contracts/dashboard"
	"aphel/contracts/deals"
	"aphel/contracts/money"
	"aphel/contracts/workflow"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/native"
	"aphel/query"
	"aphel/record"
	"aphel/records"

	"github.com/shopspring/decimal"
)

func readsDeals(scope *access.Scope) bool { return scope.Has(crm.ReadDeals) }

func planned(ctx context.Context, conditions []query.Filter) (*query.Plan, error) {
	if access.Require(ctx, crm.ReadDeals) != nil {
		return nil, fault.New(fault.Forbidden, access.CodePermissionDenied, "missing permission deals.read")
	}
	owner, err := native.EntityOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	plan, err := query.Prepare(ctx, owner, &query.Query{Filter: query.And(conditions...), Limit: 1})
	if err != nil {
		return nil, err
	}
	return plan, plan.Constrain(ctx)
}

func visibleFields(ctx context.Context) (*fields.Set, error) {
	owner, err := native.EntityOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	return fields.Visible(ctx, owner)
}

func hidesAmounts(set *fields.Set) bool { return set.Hides(amountField) || set.Hides(money.BaseField) }

func withoutAmounts(data any) {
	switch known := data.(type) {
	case map[string]any:
		for key, value := range known {
			if key == amountField || strings.HasSuffix(key, "_amount") {
				delete(known, key)
				continue
			}
			withoutAmounts(value)
		}
	case []any:
		for _, value := range known {
			withoutAmounts(value)
		}
	}
}

func masked(set *fields.Set, data map[string]any) map[string]any {
	if hidesAmounts(set) {
		withoutAmounts(data)
	}
	return data
}

func (t openTotal) forecast(stages map[string]int) decimal.Decimal {
	probability, known := stages[t.stage]
	if t.probability != nil {
		probability, known = *t.probability, true
	}
	if !known {
		return decimal.Zero
	}
	return t.total.amount.Mul(decimal.NewFromInt(int64(probability))).Shift(-2)
}

func openIndicators(ctx context.Context, view *dashboard.View) (map[string]any, error) {
	plan, err := planned(ctx, view.Filters(ofStatus(open)))
	if err != nil {
		return nil, err
	}
	rows, err := openTotals(ctx, plan)
	if err != nil {
		return nil, err
	}
	var pipelines []string
	known := map[string]bool{}
	for _, row := range rows {
		if !known[row.pipeline] {
			known[row.pipeline], pipelines = true, append(pipelines, row.pipeline)
		}
	}
	catalog, err := workflow.CatalogOf(ctx)
	if err != nil {
		return nil, err
	}
	stages, err := catalog.Stages(ctx, pipelines...)
	if err != nil {
		return nil, err
	}
	chances := make(map[string]int, len(stages))
	for _, stage := range stages {
		chances[stage.ID] = stage.Probability
	}
	every, forecast := total{}, decimal.Zero
	for _, row := range rows {
		every, forecast = every.plus(row.total), forecast.Add(row.forecast(chances))
	}
	return map[string]any{"open_count": every.count, "pipeline_amount": *deals.RevenueMoney(&every.amount), "forecast_amount": *deals.RevenueMoney(&forecast)}, nil
}

func closedIndicators(ctx context.Context, view *dashboard.View, amounts bool) (current, previous map[string]any, err error) {
	metrics := []query.Metric{{Function: query.Count}}
	if amounts {
		metrics = append(metrics, query.Metric{Function: query.Sum, Field: new(money.BaseField)})
	}
	winning, err := view.Totals(ctx, kind, []query.Filter{ofStatus(won)}, metrics, closedField)
	if err != nil {
		return nil, nil, err
	}
	losing, err := view.Totals(ctx, kind, []query.Filter{ofStatus(lost)}, metrics[:1], closedField)
	if err != nil {
		return nil, nil, err
	}
	built := func(value func(*query.Aggregated, string) *decimal.Decimal) map[string]any {
		wins, losses := whole(value(winning, query.CountMetric)), whole(value(losing, query.CountMetric))
		shown := map[string]any{"won_count": wins, "lost_count": losses, "conversion_rate": share(wins, wins+losses)}
		if amounts {
			amount := filled(value(winning, winning.Metrics[1].Key))
			shown["won_amount"] = *deals.RevenueMoney(&amount)
		}
		return shown
	}
	current = built((*query.Aggregated).Total)
	if view.Previous != nil {
		previous = built((*query.Aggregated).PreviousTotal)
	}
	return current, previous, nil
}

var salesWidget = &dashboard.Widget{
	Key: "sales_indicators", Title: "Sales indicators", Category: "sales", Permissions: []access.Permission{crm.ReadDeals}, Order: new(10), Size: dashboard.Large,
	Data: func(ctx context.Context, view *dashboard.View, _ map[string]any) (any, error) {
		data, err := openIndicators(ctx, view)
		if err != nil {
			return nil, err
		}
		set, err := visibleFields(ctx)
		if err != nil {
			return nil, err
		}
		current, previous, err := closedIndicators(ctx, view, !set.Hides(amountField))
		if err != nil {
			return nil, err
		}
		for key, value := range current {
			data[key] = value
		}
		data["previous"] = nil
		if previous != nil {
			data["previous"] = previous
		}
		data[currencyField], err = dashboard.Currency(ctx)
		return masked(set, data), err
	},
}

var stagesWidget = &dashboard.Widget{
	Key: "deals_by_stage", Title: "Deals by stage", Category: "reports", Permissions: []access.Permission{crm.ReadDeals}, Order: new(50), Size: dashboard.Large, IgnoresPeriod: true,
	Defaults:   map[string]any{pipelineField: nil},
	References: []dashboard.ReferenceSetting{{Field: pipelineField, PackageField: "pipeline", Kind: crm.Pipeline}},
	Normalize:  func(settings *dashboard.Settings) { pipelineSetting(settings) },
	Data:       dealsByStage,
}

func pipelineSetting(settings *dashboard.Settings) string {
	id := settings.UUID(pipelineField)
	if id == nil {
		settings.Set(pipelineField, nil)
		return ""
	}
	return *id
}

func dealsByStage(ctx context.Context, view *dashboard.View, written map[string]any) (any, error) {
	settings := dashboard.ReadSettings(written)
	id := pipelineSetting(settings)
	if _, problems := settings.Finish(); len(problems) > 0 {
		return nil, problems.Failure("invalid widget settings")
	}
	if access.Require(ctx, crm.ReadDeals) != nil {
		return nil, fault.New(fault.Forbidden, access.CodePermissionDenied, "missing permission deals.read")
	}
	set, err := visibleFields(ctx)
	if err != nil {
		return nil, err
	}
	if err := set.Require(stageField); err != nil {
		return nil, err
	}
	currency, err := dashboard.Currency(ctx)
	if err != nil {
		return nil, err
	}
	pipeline, err := seenPipeline(ctx, id)
	if err != nil {
		return nil, err
	}
	if pipeline == nil {
		return map[string]any{"pipeline": nil, currencyField: currency, "stages": []any{}}, nil
	}
	_, active, err := activeStages(ctx, pipeline.ID)
	if err != nil {
		return nil, err
	}
	plan, err := planned(ctx, view.Filters(*query.Where(pipelineField, "eq", pipeline.ID)))
	if err != nil {
		return nil, err
	}
	totals, err := stageTotals(ctx, plan)
	if err != nil {
		return nil, err
	}
	stages := make([]any, len(active))
	for index, stage := range active {
		found := totals[stage.ID]
		stages[index] = map[string]any{
			"id": stage.ID, "name": stage.Name, "kind": string(stage.Kind), probabilityField: stage.Probability, "count": found.count, amountField: *deals.RevenueMoney(&found.amount),
		}
	}
	return masked(set, map[string]any{"pipeline": map[string]any{"id": pipeline.ID, "name": pipeline.Name}, currencyField: currency, "stages": stages}), nil
}

func counted(ctx context.Context, view *dashboard.View, conditions ...query.Filter) (int, error) {
	owner, err := native.EntityOf(ctx, kind)
	if err != nil {
		return 0, err
	}
	_, found, err := query.List(ctx, owner, &query.Query{Filter: query.And(view.Filters(conditions...)...), Limit: 1})
	return found, err
}

var summarySource = &dashboard.Source{
	Key: "deals.summary", Collection: "summary", Available: readsDeals,
	Data: func(ctx context.Context, view *dashboard.View, _ map[string]any) (any, error) {
		totals, previous := map[string]any{"open_deals": nil, "won_deals": nil, "lost_deals": nil, "previous": nil}, map[string]any{"won_deals": nil, "lost_deals": nil}
		if access.Require(ctx, crm.ReadDeals) == nil {
			var err error
			if totals["open_deals"], err = counted(ctx, view, ofStatus(open)); err != nil {
				return nil, err
			}
			for key, status := range map[string]string{"won_deals": won, "lost_deals": lost} {
				found, err := view.Totals(ctx, kind, []query.Filter{ofStatus(status)}, []query.Metric{{Function: query.Count}}, closedField)
				if err != nil {
					return nil, err
				}
				totals[key], previous[key] = whole(found.Total(query.CountMetric)), whole(found.PreviousTotal(query.CountMetric))
			}
		}
		if view.Previous != nil {
			totals["previous"] = previous
		}
		return totals, nil
	},
}

var staleSource = &dashboard.Source{Key: "deals.stale", Collection: "pending", Available: readsDeals, Data: staleDeals}

func staleDeals(ctx context.Context, view *dashboard.View, written map[string]any) (any, error) {
	settings := dashboard.ReadSettings(written)
	days, limit, mine := settings.Integer("stale_days", 14, 1, 365), settings.Integer("limit", 5, 1, 20), settings.Boolean("only_mine", true)
	if access.Require(ctx, crm.ReadDeals) != nil {
		return map[string]any{"stale_deals": nil}, nil
	}
	before := field.MomentText(view.Now.AddDate(0, 0, -int(days)))
	conditions := []query.Filter{ofStatus(open), *workflow.StaleFilter(
		*query.Where("updated_at", "lt", before), *query.Or(*query.Where(activityField, "is_empty", nil), *query.Where(activityField, "lt", before)),
	)}
	if mine && view.Subject == nil {
		conditions = append(conditions, *query.Where(ownerField, "eq", "me"))
	}
	owner, err := native.EntityOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	ids, count, err := query.List(ctx, owner, &query.Query{Filter: query.And(view.Filters(conditions...)...), Sort: query.ParseSort("updated_at"), Limit: int(limit)})
	if err != nil {
		return nil, err
	}
	items, err := staleItems(ctx, owner, ids)
	return map[string]any{"stale_deals": map[string]any{"count": count, "stale_days": days, "items": items}}, err
}

func staleItems(ctx context.Context, owner *record.Entity, ids []string) ([]any, error) {
	shown := make([]any, 0, len(ids))
	if len(ids) == 0 {
		return shown, nil
	}
	found, err := records.Routed(ctx, owner, ids)
	if err != nil {
		return nil, err
	}
	touched, err := lastTouches(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, item := range found {
		id := item["id"].(string)
		one := map[string]any{"id": id, titleField: item[titleField], currencyField: item[currencyField], "owner": item["owner"], "stage_name": nil, "last_touched_at": clock.Text(touched[id])}
		if amount, visible := item[amountField]; visible {
			one[amountField] = amount
		}
		if stage, visible := item["stage"].(map[string]any); visible {
			one["stage_name"] = stage["name"]
		}
		shown = append(shown, one)
	}
	return shown, nil
}

func sourceSettings(settings *dashboard.Settings) (limit int64, onlyWon bool) {
	return settings.Integer("limit", 8, 3, 20), settings.Boolean("only_won", false)
}

var sourcesWidget = &dashboard.Widget{
	Key: "deals_by_source", Title: "Oportunidades por origem", Category: "sales", Permissions: []access.Permission{crm.ReadDeals}, Size: dashboard.Medium,
	Defaults:  map[string]any{"limit": 8, "only_won": false},
	Normalize: func(settings *dashboard.Settings) { sourceSettings(settings) },
	Data:      dealsBySource,
}

func dealsBySource(ctx context.Context, view *dashboard.View, written map[string]any) (any, error) {
	settings := dashboard.ReadSettings(written)
	limit, onlyWon := sourceSettings(settings)
	if _, problems := settings.Finish(); len(problems) > 0 {
		return nil, problems.Failure("invalid widget settings")
	}
	set, err := visibleFields(ctx)
	if err != nil {
		return nil, err
	}
	currency, err := dashboard.Currency(ctx)
	if err != nil {
		return nil, err
	}
	data := map[string]any{"status": "source_hidden", currencyField: currency, "only_won": onlyWon, "amount_visible": false, "rows": []any{}, "other": nil, "total": map[string]any{"count": 0, amountField: nil}}
	if set.Active(sourceField) == nil {
		return data, nil
	}
	amounts := set.Active(amountField) != nil
	found, err := bySourceTotals(ctx, view, uint32(limit), onlyWon, amounts)
	if amounts && fault.Is(err, fields.CodeNotAccessible) {
		amounts = false
		found, err = bySourceTotals(ctx, view, uint32(limit), onlyWon, false)
	}
	if err != nil {
		return nil, err
	}
	amount := func(values []*decimal.Decimal) any {
		if !amounts {
			return nil
		}
		return filled(values[1]).String()
	}
	rows, shownCount, shownAmount := make([]any, len(found.Rows)), 0, decimal.Zero
	for index := range found.Rows {
		row := &found.Rows[index]
		count := whole(row.Values[0])
		if shownCount += count; amounts {
			shownAmount = shownAmount.Add(filled(row.Values[1]))
		}
		rows[index] = map[string]any{"source": sourceNamed(row.Groups[0]), "count": count, amountField: amount(row.Values)}
	}
	every := whole(found.Totals.Values[0])
	data["status"], data["amount_visible"], data["rows"], data["total"] = "ok", amounts, rows, map[string]any{"count": every, amountField: amount(found.Totals.Values)}
	if found.Truncated && every > shownCount {
		other := map[string]any{"count": every - shownCount, amountField: nil}
		if amounts {
			other[amountField] = decimal.Max(filled(found.Totals.Values[1]).Sub(shownAmount), decimal.Zero).String()
		}
		data["other"] = other
	}
	return data, nil
}

func sourceNamed(group query.GroupValue) any {
	for _, text := range []*string{group.Label, group.Value} {
		if text != nil {
			if strings.TrimSpace(*text) == "" {
				return nil
			}
			return *text
		}
	}
	return nil
}

func bySourceTotals(ctx context.Context, view *dashboard.View, limit uint32, onlyWon, amounts bool) (*query.Aggregated, error) {
	var conditions []query.Filter
	if onlyWon {
		conditions = append(conditions, ofStatus(won))
	}
	metrics := []query.Metric{{Function: query.Count}}
	if amounts {
		metrics = append(metrics, query.Metric{Function: query.Sum, Field: new(amountField)})
	}
	wanted := &query.Aggregate{
		Type: kind, Groups: []query.GroupBy{{Field: sourceField}}, Metrics: &metrics, Period: view.Within("created_at"),
		Sort: []query.AggregateSort{{Key: query.CountMetric, Direction: query.Descending}}, Limit: &limit,
	}
	if conditions = view.Filters(conditions...); len(conditions) > 0 {
		wanted.Filter = query.And(conditions...)
	}
	return query.RunAggregate(ctx, wanted)
}
