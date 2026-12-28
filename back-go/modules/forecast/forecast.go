package forecast

import (
	"context"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/contracts/dashboard"
	"aphel/contracts/deals"
	"aphel/contracts/money"
	"aphel/fault"
	"aphel/fields"
	"aphel/files"
	"aphel/httpapi"
	"aphel/module"
	"aphel/period"
	"aphel/query"

	"github.com/shopspring/decimal"
)

const (
	monthLayout  = "2006-01"
	closingField = "expected_close_date"
	closedField  = "closed_at"
	invalidQuery = "invalid forecast query"
)

type Category string

var categories = []Category{"pipeline", "best_case", "commit"}

func (Category) Choices() []string { return []string{"pipeline", "best_case", "commit"} }

func (s *Settings) categorized() bool { return s.Categories || s.Method == commitOnly }

func (s *Settings) category(probability int) Category {
	switch {
	case probability >= s.Commit:
		return "commit"
	case probability >= s.BestCase:
		return "best_case"
	}
	return "pipeline"
}

func (s *Settings) chances(category Category) [2]int {
	switch category {
	case "commit":
		return [2]int{s.Commit, 255}
	case "best_case":
		return [2]int{s.BestCase, max(s.Commit-1, 0)}
	}
	return [2]int{0, max(s.BestCase-1, 0)}
}

func (s *Settings) weighted(amount decimal.Decimal, probability int) decimal.Decimal {
	if s.Method != commitOnly {
		return amount.Mul(decimal.NewFromInt(int64(min(probability, 100)))).Shift(-2)
	}
	if s.category(probability) == "commit" {
		return amount
	}
	return decimal.Zero
}

type Money struct{ decimal.Decimal }

func (m Money) MarshalJSON() ([]byte, error) {
	return []byte(`"` + m.RoundBank(2).StringFixed(2) + `"`), nil
}

type Bucket struct {
	Count  int   `json:"count"`
	Amount Money `json:"amount"`
}

func (b *Bucket) add(count int, amount decimal.Decimal) {
	b.Count += count
	b.Amount.Decimal = b.Amount.Add(amount)
}

type CategoryBucket struct {
	Category Category `json:"category"`
	Bucket
}

type Summary struct {
	Open       Bucket            `json:"open"`
	Forecast   Money             `json:"forecast"`
	Categories *[]CategoryBucket `json:"categories"`
	Won        *Bucket           `json:"won"`
}

func (s *Settings) empty() (blank Summary) {
	if s.categorized() {
		buckets := make([]CategoryBucket, len(categories))
		for index, category := range categories {
			buckets[index].Category = category
		}
		blank.Categories = &buckets
	}
	return blank
}

func (s *Summary) add(settings *Settings, row *deals.ProbabilityGroup) {
	s.Open.add(row.Count, row.Amount)
	if s.Categories != nil {
		(*s.Categories)[slices.Index(categories, settings.category(row.Probability))].add(row.Count, row.Amount)
	}
	s.Forecast.Decimal = s.Forecast.Add(settings.weighted(row.Amount, row.Probability))
}

type Month struct {
	Month    string    `json:"month"`
	StartsOn clock.Day `json:"starts_on"`
	Summary
}

type Report struct {
	Currency string    `json:"currency"`
	Timezone string    `json:"timezone"`
	From     clock.Day `json:"from"`
	To       clock.Day `json:"to"`
	Source   string    `json:"probability_source"`
	Settings *Settings `json:"settings"`
	Months   []Month   `json:"months"`
	Totals   Summary   `json:"totals"`
}

func owners(owner, team *string, problems *fault.Problems) (credited deals.Credited, conditions []query.Filter) {
	identify := func(written *string, field, column string) string {
		text := httpapi.Trimmed(written)
		if text == "" {
			return ""
		}
		id, ok := clock.ParseID(text)
		if !ok {
			problems.Check(field, "must be a valid id")
			return ""
		}
		conditions = append(conditions, *query.Where(column, "in", []any{id}))
		return id
	}
	credited = deals.Credited{UserID: identify(owner, "owner_id", "owner_id"), TeamID: identify(team, "team_id", "owner_team")}
	if len(conditions) == 1 {
		return credited, nil
	}
	return deals.Credited{}, conditions
}

type reportInput struct {
	OwnerID *string `json:"owner_id" query:"owner_id"`
	TeamID  *string `json:"team_id" query:"team_id"`
	Months  *int64  `json:"months" query:"months"`
}

func source(ctx context.Context, settings *Settings) (deals.ProbabilitySource, error) {
	if err := access.Require(ctx, crm.ReadDeals); err != nil {
		return 0, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return 0, err
	}
	entity, err := registry.Require(crm.Deal)
	if err != nil {
		return 0, err
	}
	set, err := fields.Visible(ctx, entity)
	if err != nil {
		return 0, err
	}
	if settings.Method == byStage || set.Hides("probability") {
		return deals.OfStage, set.Require("amount")
	}
	return deals.OfDealOrStage, set.Require("amount")
}

func open(conditions []query.Filter, from, to time.Time) *query.Query {
	return &query.Query{Limit: 1, Archived: query.WithoutArchived, Filter: query.And(append(slices.Clone(conditions),
		*query.Where("status", "eq", "open"),
		*query.Where(closingField, "gte", from.Format(time.DateOnly)),
		*query.Where(closingField, "lte", to.Format(time.DateOnly)),
	)...)}
}

func report(ctx context.Context, wanted reportInput) (*Report, error) {
	settings, err := settingsOf(ctx)
	if err != nil {
		return nil, err
	}
	var problems fault.Problems
	horizon := settings.Horizon
	within(wanted.Months, &horizon, furthest, "months", &problems)
	credited, conditions := owners(wanted.OwnerID, wanted.TeamID, &problems)
	if err := problems.Failure(invalidQuery); err != nil {
		return nil, err
	}
	zone, err := query.Zone(ctx)
	if err != nil {
		return nil, err
	}
	from := period.ByMonth.Start(period.LocalDay(clock.Now(), zone))
	to := from.AddDate(0, horizon, -1)
	chosen, err := source(ctx, settings)
	if err != nil {
		return nil, err
	}
	reader, err := deals.Probabilities(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := reader.Groups(ctx, open(conditions, from, to), chosen, credited)
	if err != nil {
		return nil, err
	}
	won, err := wonMonths(ctx, conditions, from, to, credited)
	if err != nil {
		return nil, err
	}
	currency, err := dashboard.Currency(ctx)
	shown := settings.summarize(from, horizon, rows, won)
	shown.Currency, shown.Timezone, shown.From, shown.To = currency, zone.String(), clock.Day{Time: from}, clock.Day{Time: to}
	shown.Source = map[deals.ProbabilitySource]string{deals.OfStage: "stage", deals.OfDealOrStage: "deal_or_stage"}[chosen]
	return shown, err
}

func (s *Settings) summarize(from time.Time, horizon int, rows []deals.ProbabilityGroup, won map[string]deals.CreditTotals) *Report {
	shown := &Report{Settings: s, Totals: s.empty(), Months: make([]Month, horizon)}
	places := map[string]int{}
	for index := range shown.Months {
		month := from.AddDate(0, index, 0)
		shown.Months[index] = Month{month.Format(monthLayout), clock.Day{Time: month}, s.empty()}
		places[shown.Months[index].Month] = index
	}
	for index := range rows {
		if place, ok := places[rows[index].Month.Format(monthLayout)]; ok {
			shown.Months[place].add(s, &rows[index])
			shown.Totals.add(s, &rows[index])
		}
	}
	if won == nil {
		return shown
	}
	shown.Totals.Won = &Bucket{}
	for index := range shown.Months {
		month := &shown.Months[index]
		found := won[month.StartsOn.String()]
		month.Won = &Bucket{found.Count, Money{found.Amount}}
		shown.Totals.Won.add(found.Count, found.Amount)
	}
	return shown
}

func wonMonths(ctx context.Context, conditions []query.Filter, from, to time.Time, credited deals.Credited) (map[string]deals.CreditTotals, error) {
	found, err := measuredMonths(ctx, conditions, from, to, credited)
	if fault.Forbids(err) || fault.Is(err, fields.CodeNotAccessible) {
		return nil, nil
	}
	return found, err
}

func measuredMonths(ctx context.Context, conditions []query.Filter, from, to time.Time, credited deals.Credited) (map[string]deals.CreditTotals, error) {
	if credited.Any() {
		reader, known, err := module.Provider[deals.CreditReader](ctx)
		if err != nil || !known {
			return nil, err
		}
		return reader.WonMonths(ctx, credited, money.BaseField, from, to)
	}
	amount := query.Metric{Function: query.Sum, Field: new(money.BaseField)}
	result, err := query.RunAggregate(ctx, &query.Aggregate{
		Type: crm.Deal, Filter: query.And(append(slices.Clone(conditions), *query.Where("status", "eq", "won"))...),
		Groups: []query.GroupBy{{Field: closedField, Granularity: new(period.ByMonth)}}, Metrics: &[]query.Metric{{Function: query.Count}, amount},
		Period: &query.AggregatePeriod{Field: closedField, Preset: new(string(period.Custom)), From: new(from.Format(time.DateOnly)), To: new(to.Format(time.DateOnly))},
	})
	if err != nil {
		return nil, err
	}
	months := map[string]deals.CreditTotals{}
	for index := range result.Rows {
		row := &result.Rows[index]
		if len(row.Groups) == 0 || row.Groups[0].Value == nil {
			continue
		}
		var totals deals.CreditTotals
		if count := row.Values[0]; count != nil {
			totals.Count = int(count.IntPart())
		}
		if sum := row.Values[1]; sum != nil {
			totals.Amount = *sum
		}
		months[*row.Groups[0].Value] = totals
	}
	return months, nil
}

type dealsInput struct {
	Month    string    `json:"month" query:"month"`
	Category *Category `json:"category" query:"category"`
	OwnerID  *string   `json:"owner_id" query:"owner_id"`
	TeamID   *string   `json:"team_id" query:"team_id"`
}

type Deal struct {
	ID          string      `json:"id"`
	Title       string      `json:"title"`
	Amount      *Money      `json:"amount"`
	Currency    string      `json:"currency"`
	Probability int         `json:"probability"`
	StageName   string      `json:"stage_name"`
	Owner       *files.User `json:"owner"`
	Closing     *clock.Day  `json:"expected_close_date"`
	Category    *Category   `json:"category"`
	Weighted    *Money      `json:"weighted_amount"`
}

func expected(ctx context.Context, wanted *dealsInput, page httpapi.Page) ([]Deal, int, error) {
	settings, err := settingsOf(ctx)
	if err != nil {
		return nil, 0, err
	}
	var problems fault.Problems
	month, valid := clock.ParseDay(strings.TrimSpace(wanted.Month) + "-01")
	if !valid {
		problems.Check("month", "must be a month in the format YYYY-MM")
	}
	credited, conditions := owners(wanted.OwnerID, wanted.TeamID, &problems)
	if err := problems.Failure(invalidQuery); err != nil {
		return nil, 0, err
	}
	request := deals.ProbabilityRequest{Page: page, Credited: credited}
	if wanted.Category != nil {
		request.Range = new(settings.chances(*wanted.Category))
	}
	if request.Source, err = source(ctx, settings); err != nil {
		return nil, 0, err
	}
	reader, err := deals.Probabilities(ctx)
	if err != nil {
		return nil, 0, err
	}
	found, total, err := reader.Deals(ctx, open(conditions, month.Time, month.AddDate(0, 1, -1)), request)
	if err != nil {
		return nil, 0, err
	}
	shown := make([]Deal, len(found))
	for index := range found {
		shown[index] = settings.view(&found[index])
	}
	return shown, total, nil
}

func (s *Settings) view(found *deals.ProbabilityDeal) Deal {
	shown := Deal{ID: found.ID, Title: found.Title, Currency: found.Currency, Probability: found.Probability, StageName: found.StageName}
	if found.Amount != nil {
		shown.Amount, shown.Weighted = &Money{*found.Amount}, &Money{s.weighted(*found.Amount, found.Probability)}
	}
	if found.OwnerID != nil && found.OwnerName != nil {
		shown.Owner = &files.User{ID: *found.OwnerID, Name: *found.OwnerName}
	}
	if found.ExpectedClose != nil {
		shown.Closing = &clock.Day{Time: *found.ExpectedClose}
	}
	if s.categorized() {
		shown.Category = new(s.category(found.Probability))
	}
	return shown
}
