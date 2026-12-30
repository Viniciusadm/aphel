package deals

import (
	"context"
	"slices"

	"aphel/contracts/dashboard"
	"aphel/contracts/workflow"
	"aphel/period"
	"aphel/query"

	"github.com/shopspring/decimal"
)

type reportStage struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Position    int    `json:"position"`
	Probability int    `json:"probability"`
}

type reportPipeline struct {
	ID     string        `json:"id"`
	Name   string        `json:"name"`
	Stages []reportStage `json:"stages"`
}

type conversionSummary struct {
	Created        int      `json:"created"`
	CreatedAmount  *string  `json:"created_amount"`
	Open           int      `json:"open"`
	Won            int      `json:"won"`
	WonAmount      *string  `json:"won_amount"`
	Lost           int      `json:"lost"`
	LostAmount     *string  `json:"lost_amount"`
	ConversionRate *float64 `json:"conversion_rate"`
	WinRate        *float64 `json:"win_rate"`
	AverageCycle   *int64   `json:"average_cycle_seconds"`
}

type stageFunnel struct {
	StageID         string   `json:"stage_id"`
	Reached         int      `json:"reached"`
	ReachedAmount   *string  `json:"reached_amount"`
	Advanced        int      `json:"advanced"`
	PassageRate     *float64 `json:"passage_rate"`
	Lost            int      `json:"lost"`
	LostAmount      *string  `json:"lost_amount"`
	CompletedVisits int      `json:"completed_visits"`
	Average         *int64   `json:"average_seconds"`
	OpenVisits      int      `json:"open_visits"`
	OpenAverage     *int64   `json:"open_average_seconds"`
}

type conversionSnapshot struct {
	Period             *dashboard.PeriodView `json:"period"`
	Summary            conversionSummary     `json:"summary"`
	Stages             []stageFunnel         `json:"stages"`
	UnattributedLost   int                   `json:"unattributed_lost"`
	UnattributedAmount *string               `json:"unattributed_lost_amount"`
	LostReasons        []reasonTotal         `json:"lost_reasons"`
}

type conversionReport struct {
	Pipeline *reportPipeline     `json:"pipeline"`
	Currency string              `json:"currency"`
	Timezone string              `json:"timezone"`
	Amounts  bool                `json:"amounts_visible"`
	Current  *conversionSnapshot `json:"current"`
	Previous *conversionSnapshot `json:"previous"`
}

func shownPipeline(pipeline *workflow.Pipeline, active []workflow.PipelineStage) *reportPipeline {
	shown := &reportPipeline{pipeline.ID, pipeline.Name, make([]reportStage, len(active))}
	for index, stage := range active {
		shown.Stages[index] = reportStage{stage.ID, stage.Name, statusOf(stage.Kind), stage.Position, stage.Probability}
	}
	return shown
}

func conversion(ctx context.Context, wanted conversionQuery) (*conversionReport, error) {
	report, err := openReport(ctx)
	if err != nil {
		return nil, err
	}
	if err := report.fields.Require(stageField); err != nil {
		return nil, err
	}
	id, err := pipelineAsked(wanted.PipelineID)
	if err != nil {
		return nil, err
	}
	if err := report.during(ctx, &wanted); err != nil {
		return nil, err
	}
	answer := &conversionReport{Currency: report.currency, Timezone: report.timezone, Amounts: report.amounts()}
	pipeline, err := seenPipeline(ctx, id)
	if err != nil {
		return nil, err
	}
	if pipeline == nil {
		if id != "" {
			return nil, workflow.PipelineMissing()
		}
		return answer, nil
	}
	every, active, err := activeStages(ctx, pipeline.ID)
	if err != nil {
		return nil, err
	}
	answer.Pipeline = shownPipeline(pipeline, active)
	closed := func(stage workflow.PipelineStage) bool { return stage.Kind != workflow.Open }
	taken := &funnelReport{reporting: report, pipeline: pipeline.ID, known: slices.DeleteFunc(every, closed), stages: slices.DeleteFunc(active, closed)}
	if answer.Current, err = taken.snapshot(ctx, &report.current); err != nil || report.previous == nil {
		return answer, err
	}
	answer.Previous, err = taken.snapshot(ctx, report.previous)
	return answer, err
}

type funnelReport struct {
	*reporting
	pipeline string
	known    []workflow.PipelineStage
	stages   []workflow.PipelineStage
}

type measured struct {
	buckets   []funnelBucket
	losses    []stageLoss
	cycle     []cycleTime
	durations []stageDuration
}

func (f *funnelReport) measure(ctx context.Context, during *period.Period, inPipeline query.Filter, cohort []query.Filter) (found measured, err error) {
	planned := func(conditions ...query.Filter) *query.Plan {
		if err != nil {
			return nil
		}
		var plan *query.Plan
		plan, err = f.plan(ctx, conditions...)
		return plan
	}
	created, losing := planned(cohort...), planned(append(slices.Clone(cohort), ofStatus(lost))...)
	winning, every := planned(append(slices.Clone(cohort), ofStatus(won))...), planned(inPipeline)
	if err != nil {
		return found, err
	}
	if found.buckets, err = funnelOf(ctx, created, f.known); err != nil {
		return found, err
	}
	if found.losses, err = lossesByStage(ctx, losing, f.known); err != nil {
		return found, err
	}
	if found.cycle, err = cycleTimes(ctx, winning, ""); err != nil {
		return found, err
	}
	found.durations, err = stageDurations(ctx, every, f.pipeline, f.known, during.Starts, during.Ends, f.now)
	return found, err
}

func (m *measured) sum(matches func(*funnelBucket) bool) (sum total) {
	for index := range m.buckets {
		if matches(&m.buckets[index]) {
			sum = sum.plus(m.buckets[index].total)
		}
	}
	return sum
}

func (m *measured) of(status string) total {
	return m.sum(func(bucket *funnelBucket) bool { return bucket.status == status })
}

func firstAverage(rows []cycleTime) *int64 {
	if len(rows) == 0 {
		return nil
	}
	return seconds(rows[0].average)
}

func (f *funnelReport) snapshot(ctx context.Context, during *period.Period) (*conversionSnapshot, error) {
	inPipeline := *query.Where(pipelineField, "eq", f.pipeline)
	cohort := append([]query.Filter{inPipeline}, within("created_at", during)...)
	found, err := f.measure(ctx, during, inPipeline, cohort)
	if err != nil {
		return nil, err
	}
	reasons, err := f.lostReasons(ctx, cohort)
	if err != nil {
		return nil, err
	}
	created, winning, losing := found.sum(func(*funnelBucket) bool { return true }), found.of(won), found.of(lost)
	unattributed := total{}
	for _, loss := range found.losses {
		if loss.stage == nil || !slices.ContainsFunc(f.stages, func(stage workflow.PipelineStage) bool { return stage.ID == *loss.stage }) {
			unattributed = unattributed.plus(loss.total)
		}
	}
	return &conversionSnapshot{
		Period: dashboard.ShowPeriod(during), Stages: f.funnel(&found, winning.count), LostReasons: reasons,
		UnattributedLost: unattributed.count, UnattributedAmount: f.money(unattributed.amount),
		Summary: conversionSummary{
			Created: created.count, CreatedAmount: f.money(created.amount), Open: found.of(open).count, Won: winning.count, WonAmount: f.money(winning.amount),
			Lost: losing.count, LostAmount: f.money(losing.amount), ConversionRate: share(winning.count, created.count), WinRate: share(winning.count, winning.count+losing.count),
			AverageCycle: firstAverage(found.cycle),
		},
	}, nil
}

func (f *funnelReport) funnel(found *measured, winning int) []stageFunnel {
	reached := make([]total, len(f.stages))
	for index, stage := range f.stages {
		reached[index] = found.sum(func(bucket *funnelBucket) bool {
			return bucket.status == won || bucket.furthest != nil && *bucket.furthest >= stage.Position
		})
	}
	shown := make([]stageFunnel, len(f.stages))
	for index, stage := range f.stages {
		one := stageFunnel{StageID: stage.ID, Reached: reached[index].count, ReachedAmount: f.money(reached[index].amount), Advanced: winning, LostAmount: f.money(decimal.Zero)}
		if index+1 < len(reached) {
			one.Advanced = reached[index+1].count
		}
		one.PassageRate = share(one.Advanced, one.Reached)
		for _, loss := range found.losses {
			if loss.stage != nil && *loss.stage == stage.ID {
				one.Lost, one.LostAmount = loss.total.count, f.money(loss.total.amount)
			}
		}
		for _, visits := range found.durations {
			if visits.stage == stage.ID {
				one.CompletedVisits, one.Average, one.OpenVisits, one.OpenAverage = visits.completed, seconds(visits.average), visits.open, seconds(visits.openAverage)
			}
		}
		shown[index] = one
	}
	return shown
}
