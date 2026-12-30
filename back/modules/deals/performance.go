package deals

import (
	"cmp"
	"context"
	"slices"

	"aphel/access"
	"aphel/contracts/crm"
	"aphel/contracts/dashboard"
	"aphel/contracts/workflow"
	"aphel/period"
	"aphel/query"

	"github.com/shopspring/decimal"
)

type performanceMetrics struct {
	Created        int      `json:"created"`
	Won            int      `json:"won"`
	WonAmount      *string  `json:"won_amount"`
	Lost           int      `json:"lost"`
	ConversionRate *float64 `json:"conversion_rate"`
	AverageCycle   *int64   `json:"average_cycle_seconds"`
	Activities     *int     `json:"activities_done"`

	amount decimal.Decimal
}

type performanceRow struct {
	Key      *string             `json:"key"`
	Label    *string             `json:"label"`
	Current  *performanceMetrics `json:"current"`
	Previous *performanceMetrics `json:"previous"`
}

type performanceReport struct {
	Dimension      dimension             `json:"dimension"`
	Currency       string                `json:"currency"`
	Timezone       string                `json:"timezone"`
	Period         *dashboard.PeriodView `json:"period"`
	PreviousPeriod *dashboard.PeriodView `json:"previous_period"`
	Amounts        bool                  `json:"amounts_visible"`
	Activities     bool                  `json:"activities_visible"`
	Rows           []performanceRow      `json:"rows"`
	Totals         *performanceMetrics   `json:"totals"`
	PreviousTotals *performanceMetrics   `json:"previous_totals"`
	Truncated      bool                  `json:"truncated"`
}

type tally struct {
	*reporting
	by                         dimension
	pipeline                   string
	won, lost, created, closed *query.Aggregated
	cycles, previousCycles     []cycleTime
	cycle, previousCycle       []cycleTime
}

func performance(ctx context.Context, by dimension, wanted conversionQuery) (*performanceReport, error) {
	report, err := openReport(ctx)
	if err != nil {
		return nil, err
	}
	id, err := pipelineAsked(wanted.PipelineID)
	if err != nil {
		return nil, err
	}
	if id != "" {
		if found, err := seenPipeline(ctx, id); err != nil {
			return nil, err
		} else if found == nil {
			return nil, workflow.PipelineMissing()
		}
	}
	if err := report.during(ctx, &wanted); err != nil {
		return nil, err
	}
	counted := &tally{reporting: report, by: by, pipeline: id}
	if err := counted.count(ctx); err != nil {
		return nil, err
	}
	if err := counted.time(ctx); err != nil {
		return nil, err
	}
	answer := &performanceReport{
		Dimension: by, Currency: report.currency, Timezone: report.timezone, Period: dashboard.ShowPeriod(&report.current), PreviousPeriod: dashboard.ShowPeriod(report.previous),
		Amounts: report.amounts(), Activities: counted.closed != nil, Rows: counted.rows(), Totals: counted.totals(false),
	}
	if report.previous != nil {
		answer.PreviousTotals = counted.totals(true)
	}
	for _, one := range counted.sources() {
		answer.Truncated = answer.Truncated || one.Truncated
	}
	return answer, nil
}

func (t *tally) base(more ...query.Filter) []query.Filter {
	if t.pipeline != "" {
		return append([]query.Filter{*query.Where(pipelineField, "eq", t.pipeline)}, more...)
	}
	return more
}

func (t *tally) grouped(ctx context.Context, recordType, during string, conditions []query.Filter, metrics *[]query.Metric) (*query.Aggregated, error) {
	wanted := &query.Aggregate{
		Type: recordType, Groups: []query.GroupBy{{Field: t.by.field()}}, Metrics: metrics, Compare: t.previous != nil, Limit: new(uint32(mostGroups)),
		Period: &query.AggregatePeriod{Field: during, Preset: new(string(period.Custom)), From: new(t.current.From.Format(period.DayLayout)), To: new(t.current.To.Format(period.DayLayout))},
	}
	if len(conditions) > 0 {
		wanted.Filter = query.And(conditions...)
	}
	return query.RunAggregate(ctx, wanted)
}

func (t *tally) count(ctx context.Context) (err error) {
	counting := &[]query.Metric{{Function: query.Count}}
	if t.won, err = t.grouped(ctx, kind, closedField, t.base(ofStatus(won)), t.metrics()); err != nil {
		return err
	}
	if t.lost, err = t.grouped(ctx, kind, closedField, t.base(ofStatus(lost)), counting); err != nil {
		return err
	}
	if t.created, err = t.grouped(ctx, kind, "created_at", t.base(), counting); err != nil {
		return err
	}
	if !t.by.ofPeople() || access.Require(ctx, crm.ReadTasks) != nil {
		return nil
	}
	conditions := []query.Filter{*query.Where(statusField, "eq", "done")}
	if t.pipeline != "" {
		conditions = append(conditions, *query.Where("deal.pipeline_id", "eq", t.pipeline))
	}
	t.closed, err = t.grouped(ctx, crm.Activity, "completed_at", conditions, counting)
	return err
}

func (t *tally) time(ctx context.Context) error {
	measure := func(during *period.Period, rows, every *[]cycleTime) error {
		plan, err := t.plan(ctx, append(t.base(ofStatus(won)), within(closedField, during)...)...)
		if err != nil {
			return err
		}
		if *rows, err = cycleTimes(ctx, plan, t.by); err != nil {
			return err
		}
		*every, err = cycleTimes(ctx, plan, "")
		return err
	}
	if err := measure(&t.current, &t.cycles, &t.cycle); err != nil || t.previous == nil {
		return err
	}
	return measure(t.previous, &t.previousCycles, &t.previousCycle)
}

func (t *tally) sources() (known []*query.Aggregated) {
	for _, one := range []*query.Aggregated{t.won, t.lost, t.created, t.closed} {
		if one != nil {
			known = append(known, one)
		}
	}
	return known
}

func same(left, right *string) bool {
	return left == right || left != nil && right != nil && *left == *right
}

func valueOf(found *query.Aggregated, key *string, column int, previous bool) *decimal.Decimal {
	for index := range found.Rows {
		row := &found.Rows[index]
		if !same(row.Groups[0].Value, key) {
			continue
		}
		values := row.Values
		if previous {
			values = row.Previous
		}
		if column < len(values) {
			return values[column]
		}
	}
	return nil
}

func (t *tally) metricsFor(key *string, previous bool) *performanceMetrics {
	built := t.assemble(func(found *query.Aggregated, column int) *decimal.Decimal {
		return valueOf(found, key, column, previous)
	})
	cycles := t.cycles
	if previous {
		cycles = t.previousCycles
	}
	for _, one := range cycles {
		if same(one.key, key) {
			built.AverageCycle = seconds(one.average)
		}
	}
	return built
}

func (t *tally) assemble(value func(found *query.Aggregated, column int) *decimal.Decimal) *performanceMetrics {
	built := &performanceMetrics{Created: whole(value(t.created, 0)), Won: whole(value(t.won, 0)), Lost: whole(value(t.lost, 0))}
	if t.amounts() {
		built.amount = filled(value(t.won, 1))
		built.WonAmount = t.money(built.amount)
	}
	built.ConversionRate = share(built.Won, built.Won+built.Lost)
	if t.closed != nil {
		built.Activities = new(whole(value(t.closed, 0)))
	}
	return built
}

func (t *tally) totals(previous bool) *performanceMetrics {
	built := t.assemble(func(found *query.Aggregated, column int) *decimal.Decimal {
		if previous {
			return found.PreviousTotal(found.Metrics[column].Key)
		}
		return found.Total(found.Metrics[column].Key)
	})
	if built.AverageCycle = firstAverage(t.cycle); previous {
		built.AverageCycle = firstAverage(t.previousCycle)
	}
	return built
}

func (t *tally) rows() []performanceRow {
	rows := []performanceRow{}
	for _, found := range t.sources() {
		for index := range found.Rows {
			group := found.Rows[index].Groups[0]
			at := slices.IndexFunc(rows, func(known performanceRow) bool { return same(known.Key, group.Value) })
			if at < 0 {
				rows, at = append(rows, performanceRow{Key: group.Value}), len(rows)
			}
			if rows[at].Label == nil {
				rows[at].Label = group.Label
			}
		}
	}
	for index := range rows {
		rows[index].Current = t.metricsFor(rows[index].Key, false)
		if t.previous != nil {
			rows[index].Previous = t.metricsFor(rows[index].Key, true)
		}
	}
	slices.SortFunc(rows, func(left, right performanceRow) int {
		return cmp.Or(
			absentLast(left.Key, right.Key), right.Current.amount.Cmp(left.Current.amount), cmp.Compare(right.Current.Won, left.Current.Won),
			cmp.Compare(right.Current.Created, left.Current.Created), compareText(left.Label, right.Label), compareText(left.Key, right.Key),
		)
	})
	return rows
}
