package goals

import (
	"math"
	"strings"
	"time"

	"aphel/clock"
	"aphel/contracts/deals"
	"aphel/crud"
	"aphel/fault"
	"aphel/payload"
	"aphel/period"
	"aphel/table"

	"github.com/shopspring/decimal"
)

const (
	recordType    = "goals.goal"
	largestTarget = "9999999999999999.99"
	invalid       = "invalid goal"
)

type OwnerType string

const (
	ofUser         OwnerType = "user"
	ofTeam         OwnerType = "team"
	ofOrganization OwnerType = "organization"
)

func (OwnerType) Choices() []string { return []string{"user", "team", "organization"} }

type Metric string

const (
	wonAmount      Metric = "won_amount"
	wonCount       Metric = "won_count"
	activitiesDone Metric = "activities_done"
	newContacts    Metric = "new_contacts"
)

func (Metric) Choices() []string {
	return []string{"won_amount", "won_count", "activities_done", "new_contacts"}
}

func (m Metric) counts() bool { return m != wonAmount }

func (m Metric) written(value decimal.Decimal) string {
	if m.counts() {
		return value.Truncate(0).String()
	}
	return value.RoundBank(2).StringFixed(2)
}

type Period string

func (Period) Choices() []string { return []string{"month", "quarter", "year"} }

func (p Period) bounds(day clock.Day) (starts, ends clock.Day) {
	length := period.Granularity(p)
	start := length.Start(day.Time)
	return clock.Day{Time: start}, clock.Day{Time: length.Next(start).AddDate(0, 0, -1)}
}

type CreditMode string

const split CreditMode = "split"

func (CreditMode) Choices() []string { return []string{"owner", "split"} }

type goal struct {
	ID        string       `db:"id,key"`
	OwnerType OwnerType    `db:"owner_type,audit"`
	UserID    *string      `db:"user_id,audit"`
	TeamID    *string      `db:"team_id,audit"`
	Metric    Metric       `db:"metric,audit"`
	Period    Period       `db:"period,audit"`
	StartsOn  clock.Day    `db:"starts_on,audit"`
	EndsOn    clock.Day    `db:"ends_on,audit"`
	Target    string       `db:"target,audit"`
	Credit    CreditMode   `db:"credit_mode,audit"`
	CreatedBy *string      `db:"created_by,fixed"`
	CreatedAt clock.Moment `db:"created_at"`
	UpdatedAt clock.Moment `db:"updated_at"`
	OwnerName *string      `db:"owner_name" read:"COALESCE(u.display_name, t.name)"`
}

var goals = table.New[goal]("goals")

var resource = crud.Resource[goal]{Table: goals, Type: recordType, Event: "goal", Payload: func(row *goal) any {
	return map[string]any{
		"owner_type": row.OwnerType, "user_id": row.UserID, "team_id": row.TeamID, "metric": row.Metric,
		"period": row.Period, "starts_on": row.StartsOn, "target": row.Target,
	}
}}

func (g *goal) target() decimal.Decimal {
	value, _ := decimal.NewFromString(g.Target)
	return value
}

func (g *goal) splitCredit() (credited deals.Credited) {
	if g.Credit != split || g.Metric != wonAmount {
		return credited
	}
	switch g.OwnerType {
	case ofUser:
		credited.UserID = *g.UserID
	case ofTeam:
		credited.TeamID = *g.TeamID
	}
	return credited
}

type Status string

const (
	upcoming Status = "upcoming"
	onTrack  Status = "on_track"
	behind   Status = "behind"
	achieved Status = "achieved"
	missed   Status = "missed"
)

type Progress struct {
	Actual   string  `json:"actual"`
	Ratio    float64 `json:"ratio"`
	Expected float64 `json:"expected_ratio"`
	Status   Status  `json:"status"`
}

func (g *goal) elapsed(today time.Time) float64 {
	switch {
	case today.Before(g.StartsOn.Time):
		return 0
	case today.After(g.EndsOn.Time):
		return 1
	}
	past := period.Period{From: g.StartsOn.Time, To: today}
	whole := period.Period{From: g.StartsOn.Time, To: g.EndsOn.Time}
	return float64(past.Days()) / float64(whole.Days())
}

func (g *goal) progress(actual decimal.Decimal, today time.Time) *Progress {
	target, ratio, expected := g.target(), 1.0, g.elapsed(today)
	if !target.IsZero() {
		ratio = actual.Div(target).InexactFloat64()
	}
	found := &Progress{Actual: g.Metric.written(actual), Ratio: rounded(ratio), Expected: rounded(expected), Status: behind}
	switch {
	case actual.GreaterThanOrEqual(target):
		found.Status = achieved
	case today.Before(g.StartsOn.Time):
		found.Status = upcoming
	case today.After(g.EndsOn.Time):
		found.Status = missed
	case ratio >= expected:
		found.Status = onTrack
	}
	return found
}

func rounded(value float64) float64 { return math.Round(value*10_000) / 10_000 }

func readDay(written, field string, problems *fault.Problems) (clock.Day, bool) {
	day, ok := clock.ParseDay(strings.TrimSpace(written))
	if !ok {
		problems.Check(field, "must be a date in the format YYYY-MM-DD")
	}
	return day, ok
}

func readTarget(written any, metric Metric, problems *fault.Problems) string {
	text, isText := written.(string)
	if !isText {
		encoded, _ := payload.Encode(written)
		text = string(encoded)
	}
	value, err := decimal.NewFromString(strings.TrimSpace(text))
	most := decimal.RequireFromString(largestTarget)
	switch {
	case err != nil || !value.IsPositive() || value.GreaterThan(most):
		problems.Check("target", "must be a number greater than 0 and at most "+largestTarget)
	case metric.counts() && !value.IsInteger():
		problems.Check("target", "must be a whole number for count metrics")
	case !value.Equal(value.Truncate(2)):
		problems.Check("target", "must have at most 2 decimal places")
	}
	return value.StringFixed(2)
}
