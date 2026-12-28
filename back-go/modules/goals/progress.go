package goals

import (
	"context"
	"time"

	"aphel/contracts/crm"
	"aphel/contracts/deals"
	"aphel/contracts/money"
	"aphel/fault"
	"aphel/fields"
	"aphel/module"
	"aphel/period"
	"aphel/query"

	"github.com/shopspring/decimal"
)

type source struct {
	module string
	entity string
	status string
	field  string
	metric query.Metric
}

var counted = query.Metric{Function: query.Count}

var sources = map[Metric]source{
	wonAmount:      {"deals", crm.Deal, "won", "closed_at", query.Metric{Function: query.Sum, Field: new(money.BaseField)}},
	wonCount:       {"deals", crm.Deal, "won", "closed_at", counted},
	activitiesDone: {"tasks", crm.Activity, "done", "completed_at", counted},
	newContacts:    {"people", crm.Contact, "", "created_at", counted},
}

func available(ctx context.Context, metric Metric) (bool, error) {
	app, err := module.From(ctx)
	if err != nil {
		return false, err
	}
	state, err := app.State(ctx)
	if err != nil {
		return false, err
	}
	return state.Enabled(sources[metric].module), nil
}

func (g *goal) aggregate() *query.Aggregate {
	from := sources[g.Metric]
	var conditions []query.Filter
	if from.status != "" {
		conditions = append(conditions, *query.Where("status", "eq", from.status))
	}
	switch g.OwnerType {
	case ofUser:
		conditions = append(conditions, *query.Where("owner_id", "in", []any{*g.UserID}))
	case ofTeam:
		conditions = append(conditions, *query.Where("owner_team", "in", []any{*g.TeamID}))
	}
	wanted := &query.Aggregate{Type: from.entity, Metrics: &[]query.Metric{from.metric}, Period: &query.AggregatePeriod{
		Field: from.field, Preset: new(string(period.Custom)), From: new(g.StartsOn.String()), To: new(g.EndsOn.String()),
	}}
	if len(conditions) > 0 {
		wanted.Filter = query.And(conditions...)
	}
	return wanted
}

func (g *goal) measure(ctx context.Context) (*decimal.Decimal, error) {
	if credited := g.splitCredit(); credited.Any() {
		reader, found, err := module.Provider[deals.CreditReader](ctx)
		if err != nil || !found {
			return nil, err
		}
		totals, err := reader.WonTotal(ctx, credited, money.BaseField, g.StartsOn.Time, g.EndsOn.Time)
		return &totals.Amount, err
	}
	metric := sources[g.Metric].metric
	result, err := query.RunAggregate(ctx, g.aggregate())
	if err != nil {
		return nil, err
	}
	if total := result.Total(metric.Key()); total != nil {
		return total, nil
	}
	return &decimal.Decimal{}, nil
}

func progressOf(ctx context.Context, row *goal, today time.Time) (*Progress, error) {
	if known, err := available(ctx, row.Metric); err != nil || !known {
		return nil, err
	}
	actual, err := row.measure(ctx)
	if fault.Forbids(err) || fault.Is(err, fields.CodeNotAccessible) {
		return nil, nil
	}
	if err != nil || actual == nil {
		return nil, err
	}
	return row.progress(*actual, today), nil
}
