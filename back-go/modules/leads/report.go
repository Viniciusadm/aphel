package leads

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"aphel/clock"
	"aphel/contracts/people"
	"aphel/fault"
	"aphel/field"
)

const (
	usualDays   = 90
	longestDays = 731
	day         = 24 * time.Hour
)

type reportParameters struct {
	Kind *string `query:"record_type"`
	From *string `query:"from"`
	To   *string `query:"to"`
}

type window struct {
	from, to time.Time
}

func (w *window) start() time.Time { return w.from }

func (w *window) end() time.Time { return w.to.Add(day) }

func (w *window) holds(at time.Time) bool { return !at.Before(w.start()) && at.Before(w.end()) }

type span struct {
	record  string
	stage   string
	entered clock.Moment
	left    *clock.Moment
}

type stageCount struct {
	stage string
	count int
}

type reasonCount struct {
	ID    *string `json:"reason_id"`
	Name  string  `json:"reason_name"`
	Count int     `json:"count"`
}

type stageReport struct {
	Stage          string   `json:"stage"`
	Label          string   `json:"label"`
	Color          *string  `json:"color"`
	Active         bool     `json:"is_active"`
	Current        int      `json:"current"`
	Entered        int      `json:"entered"`
	Next           *string  `json:"next_stage"`
	Converted      int      `json:"converted"`
	ConversionRate *float64 `json:"conversion_rate"`
	Completed      int      `json:"completed"`
	AverageDays    *float64 `json:"average_days"`
}

type lifecycleReport struct {
	Kind              string        `json:"record_type"`
	From              string        `json:"from"`
	To                string        `json:"to"`
	Stages            []stageReport `json:"stages"`
	Disqualifications []reasonCount `json:"disqualifications"`
}

func dayOf(name string, written *string, otherwise time.Time, problems *fault.Problems) time.Time {
	text := trimmed(written)
	if text == nil {
		return otherwise
	}
	parsed, valid := clock.ParseDay(*text)
	if !valid {
		problems.Check(name, "must be a date (YYYY-MM-DD)")
		return otherwise
	}
	return parsed.Time
}

func (p *reportParameters) read(now time.Time) (kind string, period *window, err error) {
	var problems fault.Problems
	kind = people.Record
	if written := trimmed(p.Kind); written != nil && sideTables[*written] != "" {
		kind = *written
	} else if written != nil {
		problems.Check("record_type", "must be contact or company")
	}
	period = &window{to: dayOf("to", p.To, now.UTC().Truncate(day), &problems)}
	period.from = dayOf("from", p.From, period.to.AddDate(0, 0, 1-usualDays), &problems)
	if period.from.After(period.to) {
		problems.Check("from", "must not be after to")
	} else if period.to.Sub(period.from) >= longestDays*day {
		problems.Check("from", fmt.Sprintf("the period can have at most %d days", longestDays))
	}
	return kind, period, problems.Failure("invalid report")
}

func report(ctx context.Context, parameters *reportParameters) (*lifecycleReport, error) {
	kind, period, err := parameters.read(clock.Now())
	if err != nil {
		return nil, err
	}
	entity, err := readable(ctx, kind)
	if err != nil {
		return nil, err
	}
	options, err := optionsOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	visible := visibleRecords{entity}
	spans, err := visible.spans(ctx, period.start())
	if err != nil {
		return nil, err
	}
	current, err := visible.current(ctx)
	if err != nil {
		return nil, err
	}
	built := &lifecycleReport{
		Kind: kind, From: period.from.Format(time.DateOnly), To: period.to.Format(time.DateOnly),
		Stages: stageReports(orderedStages(options, spans, current), period, spans, current), Disqualifications: []reasonCount{},
	}
	if kind == people.Record {
		found, err := visible.disqualified(ctx, period)
		if err != nil {
			return nil, err
		}
		built.Disqualifications = append(built.Disqualifications, found...)
	}
	return built, nil
}

func orderedStages(options stageOptions, spans []span, current []stageCount) stageOptions {
	active := slices.DeleteFunc(slices.Clone(options), func(option field.Option) bool { return !option.Active })
	slices.SortStableFunc(active, func(left, right field.Option) int { return cmp.Compare(left.Position, right.Position) })
	add := func(value string) {
		if active.find(value) != nil {
			return
		}
		retired := field.Option{Value: value, Label: value}
		if known := options.find(value); known != nil {
			retired.Label, retired.Color = known.Label, known.Color
		}
		active = append(active, retired)
	}
	for index := range spans {
		add(spans[index].stage)
	}
	for _, counted := range current {
		add(counted.stage)
	}
	return active
}

func journeys(spans []span) (grouped [][]span) {
	sorted := slices.Clone(spans)
	slices.SortStableFunc(sorted, func(left, right span) int {
		return cmp.Or(strings.Compare(left.record, right.record), left.entered.Compare(right.entered.Time))
	})
	start := 0
	for index := range sorted {
		if index+1 == len(sorted) || sorted[index+1].record != sorted[index].record {
			grouped, start = append(grouped, sorted[start:index+1]), index+1
		}
	}
	return grouped
}

func stageReports(stages stageOptions, period *window, spans []span, current []stageCount) []stageReport {
	rank := make(map[string]int, len(stages))
	reports := make([]stageReport, len(stages))
	totals := make([]float64, len(stages))
	for index, option := range stages {
		rank[option.Value] = index
		reports[index] = stageReport{Stage: option.Value, Label: option.Label, Color: option.Color, Active: option.Active}
		if index > 0 {
			reports[index-1].Next = &reports[index].Stage
		}
	}
	for _, counted := range current {
		reports[rank[counted.stage]].Current = counted.count
	}
	for _, journey := range journeys(spans) {
		countJourney(journey, period, rank, reports, totals)
	}
	for index := range reports {
		found := &reports[index]
		if found.Entered > 0 && index+1 < len(reports) {
			found.ConversionRate = new(float64(found.Converted) / float64(found.Entered))
		}
		if found.Completed > 0 {
			found.AverageDays = new(totals[index] / float64(found.Completed))
		}
	}
	return reports
}

func countJourney(journey []span, period *window, rank map[string]int, reports []stageReport, totals []float64) {
	converted, furthest := map[int]bool{}, -1
	for _, passage := range slices.Backward(journey) {
		index := rank[passage.stage]
		if period.holds(passage.entered.Time) {
			converted[index] = converted[index] || furthest > index
			if passage.left != nil {
				reports[index].Completed++
				totals[index] += daysBetween(passage.entered, *passage.left)
			}
		}
		furthest = max(furthest, index)
	}
	for index, advanced := range converted {
		reports[index].Entered++
		if advanced {
			reports[index].Converted++
		}
	}
}
