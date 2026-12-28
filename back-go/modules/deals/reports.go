package deals

import (
	"cmp"
	"context"
	"math"
	"net/http"
	"slices"
	"time"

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
	"aphel/httpapi"
	"aphel/native"
	"aphel/organization"
	"aphel/period"
	"aphel/query"
	"aphel/record"

	"github.com/shopspring/decimal"
)

type dimension string

const (
	byOwner    dimension = "owner"
	byTeam     dimension = "team"
	bySource   dimension = "source"
	byPipeline dimension = "pipeline"
)

func (dimension) Choices() []string { return []string{"owner", "team", "source", "pipeline"} }

func (d dimension) field() string {
	return map[dimension]string{byOwner: ownerField, byTeam: "owner_team", bySource: sourceField, byPipeline: pipelineField}[d]
}

func (d dimension) ofPeople() bool { return d == byOwner || d == byTeam }

type conversionQuery struct {
	PipelineID *string        `query:"pipeline_id"`
	Period     *period.Preset `query:"period"`
	From       *string        `query:"from"`
	To         *string        `query:"to"`
	Compare    *bool          `query:"compare_to_previous"`
}

type performanceQuery struct {
	Dimension  *dimension     `query:"dimension"`
	PipelineID *string        `query:"pipeline_id"`
	Period     *period.Preset `query:"period"`
	From       *string        `query:"from"`
	To         *string        `query:"to"`
	Compare    *bool          `query:"compare_to_previous"`
}

func reportRoutes(r *httpapi.Group) {
	r.Get("/deals/reports/conversion", asked(conversion))
	r.Get("/deals/reports/performance", asked(func(ctx context.Context, wanted performanceQuery) (*performanceReport, error) {
		by := byOwner
		if wanted.Dimension != nil {
			by = *wanted.Dimension
		}
		return performance(ctx, by, conversionQuery{wanted.PipelineID, wanted.Period, wanted.From, wanted.To, wanted.Compare})
	}))
}

func asked[Q, T any](answer func(context.Context, Q) (T, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		wanted, err := httpapi.CheckedQuery[Q](r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(answer(r.Context(), wanted))
	}
}

type reporting struct {
	owner    *record.Entity
	fields   *fields.Set
	now      time.Time
	currency string
	timezone string
	current  period.Period
	previous *period.Period
}

func (r *reporting) amounts() bool {
	return !r.fields.Hides(amountField) && !r.fields.Hides(money.BaseField)
}

func (r *reporting) money(amount decimal.Decimal) *string {
	if !r.amounts() {
		return nil
	}
	return deals.RevenueMoney(&amount)
}

func (r *reporting) plan(ctx context.Context, conditions ...query.Filter) (*query.Plan, error) {
	plan, err := query.Prepare(ctx, r.owner, &query.Query{Filter: query.And(conditions...), Limit: 1})
	if err != nil {
		return nil, err
	}
	return plan, plan.Constrain(ctx)
}

func openReport(ctx context.Context) (*reporting, error) {
	if err := access.Require(ctx, crm.ReadDeals); err != nil {
		return nil, err
	}
	owner, err := native.EntityOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	profile, err := organization.Find(ctx)
	if err != nil {
		return nil, err
	}
	built := &reporting{owner: owner, now: clock.Now(), currency: profile.Currency, timezone: profile.Timezone}
	built.fields, err = fields.Visible(ctx, owner)
	return built, err
}

func (r *reporting) during(ctx context.Context, wanted *conversionQuery) error {
	zone, err := query.Zone(ctx)
	if err != nil {
		return err
	}
	written := dashboard.PeriodQuery{Preset: (*string)(wanted.Period), From: wanted.From, To: wanted.To}
	chosen, problems := written.Selection(dashboard.UsualPeriodNames)
	if err := problems.Failure("invalid period"); err != nil {
		return err
	}
	if r.current, err = chosen.Resolve(r.now, zone); err != nil {
		return fault.Field("invalid period", "to", "must not be before from and span at most 731 days")
	}
	if wanted.Compare != nil && *wanted.Compare {
		r.previous = new(r.current.Previous())
	}
	return nil
}

func pipelineAsked(written *string) (string, error) {
	if httpapi.Trimmed(written) == "" {
		return "", nil
	}
	id, valid := clock.ParseID(*written)
	if !valid {
		return "", fault.Field("invalid report", pipelineField, "must be a UUID")
	}
	return id, nil
}

func seenPipeline(ctx context.Context, id string) (*workflow.Pipeline, error) {
	catalog, err := workflow.CatalogOf(ctx)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if id == "" {
		return usualPipeline(ctx, catalog, scope)
	}
	return (&asking{&details{}, catalog, scope, nil}).visiblePipeline(ctx, id)
}

func activeStages(ctx context.Context, pipeline string) ([]workflow.PipelineStage, []workflow.PipelineStage, error) {
	catalog, err := workflow.CatalogOf(ctx)
	if err != nil {
		return nil, nil, err
	}
	every, err := catalog.Stages(ctx, pipeline)
	active := slices.DeleteFunc(slices.Clone(every), func(stage workflow.PipelineStage) bool { return !stage.Active })
	return every, active, err
}

func ofStatus(status string) query.Filter { return *query.Where(statusField, "eq", status) }

func within(key string, during *period.Period) []query.Filter {
	return []query.Filter{*query.Where(key, "gte", field.MomentText(during.Starts)), *query.Where(key, "lt", field.MomentText(during.Ends))}
}

func share(part, whole int) *float64 {
	if whole == 0 {
		return nil
	}
	return new(math.Round(float64(part)/float64(whole)*10_000) / 10_000)
}

func seconds(average *decimal.Decimal) *int64 {
	if average == nil {
		return nil
	}
	return new(average.RoundBank(0).IntPart())
}

type reasonTotal struct {
	ID     *string `json:"id"`
	Name   *string `json:"name"`
	Count  int     `json:"count"`
	Amount *string `json:"amount"`
}

func (r *reporting) lostReasons(ctx context.Context, cohort []query.Filter) ([]reasonTotal, error) {
	found, err := query.RunAggregate(ctx, &query.Aggregate{
		Type: kind, Filter: query.And(append(slices.Clone(cohort), ofStatus(lost))...), Groups: []query.GroupBy{{Field: reasonField}}, Metrics: r.metrics(), Limit: new(uint32(mostGroups)),
	})
	if err != nil {
		return nil, err
	}
	totals := make([]reasonTotal, len(found.Rows))
	for index := range found.Rows {
		row := &found.Rows[index]
		totals[index] = reasonTotal{ID: row.Groups[0].Value, Name: row.Groups[0].Label, Count: whole(row.Values[0])}
		if r.amounts() {
			totals[index].Amount = r.money(filled(row.Values[1]))
		}
	}
	slices.SortStableFunc(totals, func(left, right reasonTotal) int {
		return cmp.Or(cmp.Compare(right.Count, left.Count), absentLast(left.ID, right.ID), compareText(left.Name, right.Name))
	})
	return totals, nil
}

const mostGroups = 1000

func (r *reporting) metrics() *[]query.Metric {
	metrics := []query.Metric{{Function: query.Count}}
	if r.amounts() {
		metrics = append(metrics, query.Metric{Function: query.Sum, Field: new(money.BaseField)})
	}
	return &metrics
}

func whole(value *decimal.Decimal) int { return int(filled(value).IntPart()) }

func filled(value *decimal.Decimal) decimal.Decimal {
	if value == nil {
		return decimal.Zero
	}
	return *value
}

func absentLast(left, right *string) int {
	switch {
	case (left == nil) == (right == nil):
		return 0
	case left == nil:
		return 1
	}
	return -1
}

func compareText(left, right *string) int {
	if left == nil || right == nil {
		return -absentLast(left, right)
	}
	return cmp.Compare(*left, *right)
}
