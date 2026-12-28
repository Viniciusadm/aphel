package dashboard

import (
	"errors"
	"strings"
	"time"

	"aphel/clock"
	"aphel/fault"
	"aphel/period"
)

type PeriodQuery struct {
	Preset *string
	From   *string
	To     *string
}

type PeriodNames struct {
	Preset, From, To string
}

var UsualPeriodNames = PeriodNames{"period", "from", "to"}

type PeriodView struct {
	Preset string `json:"preset"`
	From   string `json:"from"`
	To     string `json:"to"`
	Starts string `json:"starts_at"`
	Ends   string `json:"ends_at"`
}

func ShowPeriod(shown *period.Period) *PeriodView {
	if shown == nil {
		return nil
	}
	return &PeriodView{string(shown.Preset), shown.From.Format(period.DayLayout), shown.To.Format(period.DayLayout), clock.Text(shown.Starts), clock.Text(shown.Ends)}
}

func written(text *string) (string, bool) {
	if text == nil || strings.TrimSpace(*text) == "" {
		return "", false
	}
	return strings.TrimSpace(*text), true
}

func (q *PeriodQuery) Selection(names PeriodNames) (chosen period.Selection, problems fault.Problems) {
	chosen.Preset = period.Month
	if preset, given := written(q.Preset); given {
		if chosen.Preset = period.Preset(preset); !chosen.Preset.Known() {
			problems.Check(names.Preset, "must be today, yesterday, last_7_days, last_30_days, week, last_week, month, last_month, quarter, last_quarter, year, last_year or custom")
		}
	}
	day := func(name string, text *string) *time.Time {
		value, given := written(text)
		if !given {
			return nil
		}
		parsed, valid := clock.ParseDay(value)
		if !valid {
			problems.Check(name, "must be a date (YYYY-MM-DD)")
			return nil
		}
		return &parsed.Time
	}
	chosen.From, chosen.To = day(names.From, q.From), day(names.To, q.To)
	if chosen.Preset != period.Custom {
		chosen.From, chosen.To = nil, nil
	}
	if len(problems) > 0 || chosen.Preset != period.Custom {
		return chosen, problems
	}
	const required = "is required for a custom period"
	if chosen.From == nil {
		problems.Check(names.From, required)
	}
	if chosen.To == nil {
		problems.Check(names.To, required)
	}
	return chosen, problems
}

func (q *PeriodQuery) Resolve(names PeriodNames, now time.Time, zone *time.Location) (resolved period.Period, err error) {
	const invalid = "invalid period"
	chosen, problems := q.Selection(names)
	if err := problems.Failure(invalid); err != nil {
		return resolved, err
	}
	if resolved, err = chosen.Resolve(now, zone); err != nil {
		return resolved, fault.Field(invalid, names.To, RangeProblem(err))
	}
	return resolved, nil
}

func RangeProblem(err error) string {
	if errors.Is(err, period.ErrRangeTooLong) {
		return "a custom period spans at most 731 days"
	}
	return "must not be before from"
}
