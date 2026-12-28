package forecast

import (
	"testing"
	"time"

	"aphel/contracts/deals"
	"aphel/fault"

	"github.com/shopspring/decimal"
)

func usual() *Settings { return &Settings{Method: byDeal, BestCase: 50, Commit: 90, Horizon: 6} }

func group(month string, probability int, amount int64) deals.ProbabilityGroup {
	moment, _ := time.Parse(monthLayout, month)
	return deals.ProbabilityGroup{Month: moment, Probability: probability, Count: 1, Amount: decimal.NewFromInt(amount)}
}

func TestCategoriesFollowTheThresholds(t *testing.T) {
	for probability, category := range map[int]Category{0: "pipeline", 49: "pipeline", 50: "best_case", 89: "best_case", 90: "commit", 100: "commit"} {
		if found := usual().category(probability); found != category {
			t.Errorf("%d is %s, not %s", probability, found, category)
		}
		if chances := usual().chances(category); probability < chances[0] || probability > chances[1] {
			t.Errorf("%d is outside %s %v", probability, category, chances)
		}
	}
}

func TestWeighting(t *testing.T) {
	settings := usual()
	if found := settings.weighted(decimal.NewFromInt(333), 25); found.String() != "83.25" {
		t.Errorf("weighted %s", found)
	}
	settings.Method = commitOnly
	if low, high := settings.weighted(decimal.NewFromInt(10), 89), settings.weighted(decimal.NewFromInt(10), 90); !low.IsZero() || high.String() != "10" {
		t.Errorf("commit only gives %s and %s", low, high)
	}
}

func TestMergedSettingsAreChecked(t *testing.T) {
	next, problems := usual().merged(&settingsRequest{BestCase: new(int64(95)), Horizon: new(int64(19)), Commit: new(int64(101)), Method: new(Method("other"))})
	if len(problems) != 4 || next.Commit != 90 || next.Horizon != 6 {
		t.Errorf("%+v, %v", next, problems)
	}
	if next, problems = usual().merged(&settingsRequest{Method: new(byStage), Horizon: new(int64(18))}); len(problems) != 0 || next.Horizon != 18 || next.Method != byStage {
		t.Errorf("%+v, %v", next, problems)
	}
}

func TestSummaryFillsEveryMonth(t *testing.T) {
	settings := usual()
	settings.Categories = true
	from, _ := time.Parse(time.DateOnly, "2026-11-01")
	rows := []deals.ProbabilityGroup{group("2026-11", 50, 100), group("2027-01", 100, 40)}
	shown := settings.summarize(from, 3, rows, map[string]deals.CreditTotals{"2026-12-01": {Count: 2, Amount: decimal.NewFromInt(7)}})
	if shown.Months[2].Month != "2027-01" || shown.Months[0].Forecast.String() != "50" || shown.Months[1].Won.Count != 2 || shown.Months[2].Won.Count != 0 {
		t.Errorf("%+v", shown.Months)
	}
	if shown.Totals.Forecast.String() != "90" || (*shown.Totals.Categories)[1].Count != 1 || shown.Totals.Won.Amount.String() != "7" {
		t.Errorf("%+v", shown.Totals)
	}
	if hidden := settings.summarize(from, 1, nil, nil); hidden.Totals.Won != nil || hidden.Months[0].Won != nil {
		t.Error("won totals appear without access")
	}
}

func TestOneOwnerIsCredited(t *testing.T) {
	id, other := "0192f0c4-7d0e-7a8a-9f3e-3c2b1a0d9e8f", "0192f0c4-7d0e-7a8a-9f3e-3c2b1a0d9e90"
	var problems fault.Problems
	if credited, conditions := owners(&id, nil, &problems); credited.UserID != id || conditions != nil {
		t.Errorf("one owner: %+v, %v", credited, conditions)
	}
	if credited, conditions := owners(&id, &other, &problems); credited.Any() || len(conditions) != 2 {
		t.Errorf("owner and team: %+v, %v", credited, conditions)
	}
	if owners(nil, new("x"), &problems); len(problems) != 1 {
		t.Errorf("problems %v", problems)
	}
}
