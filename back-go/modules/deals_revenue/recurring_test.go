package deals_revenue

import (
	"testing"
	"time"

	"aphel/contracts/deals"
	lines "aphel/contracts/line_items"
	"aphel/query"

	"github.com/shopspring/decimal"
)

func line(total string, recurrence lines.Recurrence, term *int) lines.Item {
	return lines.Item{Total: decimal.RequireFromString(total), Line: lines.Line{Recurrence: recurrence, TermMonths: term}}
}

func written(value *decimal.Decimal) string {
	if text := deals.RevenueMoney(value); text != nil {
		return *text
	}
	return ""
}

func TestProjection(t *testing.T) {
	won := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	for name, sample := range map[string]struct {
		items                   []lines.Item
		mrr, arr, tcv, contract string
	}{
		"none":     {nil, "", "", "", ""},
		"one time": {[]lines.Item{line("200", lines.Once, nil)}, "", "", "200.00", ""},
		"mixed":    {[]lines.Item{line("100", lines.Monthly, new(1)), line("100", lines.Quarterly, new(0)), line("50", lines.Once, nil)}, "133.33", "1599.96", "183.33", "2026-02-27"},
		"usual":    {[]lines.Item{line("1200", lines.Yearly, nil)}, "100.00", "1200.00", "1200.00", "2027-01-30"},
	} {
		revenue := deals.Revenue{MRR: new(decimal.NewFromInt(9))}
		project(&revenue, sample.items, &won)
		end := ""
		if revenue.ContractEnd != nil {
			end = revenue.ContractEnd.Format(time.DateOnly)
		}
		if written(revenue.MRR) != sample.mrr || written(revenue.ARR) != sample.arr || written(revenue.TCV) != sample.tcv || end != sample.contract {
			t.Errorf("%s: %s %s %s %s", name, written(revenue.MRR), written(revenue.ARR), written(revenue.TCV), end)
		}
	}
}

func TestTheStartOfTheContractIsKept(t *testing.T) {
	start := time.Date(2026, 5, 10, 0, 0, 0, 0, time.UTC)
	revenue := deals.Revenue{ContractStart: &start}
	project(&revenue, []lines.Item{line("10", lines.Monthly, new(2))}, nil)
	if !revenue.ContractStart.Equal(start) || revenue.ContractEnd.Format(time.DateOnly) != "2026-07-09" {
		t.Errorf("got %v to %v", revenue.ContractStart, revenue.ContractEnd)
	}
}

func TestSumsAreConvertedByTheRateOfEachDeal(t *testing.T) {
	values := func(numbers ...string) []*decimal.Decimal {
		found := make([]*decimal.Decimal, len(numbers))
		for index, number := range numbers {
			if number != "" {
				found[index] = new(decimal.RequireFromString(number))
			}
		}
		return found
	}
	result := &query.Aggregated{Rows: []query.Row{
		{Groups: []query.GroupValue{{Value: new("5")}}, Values: values("2", "10", "120", "")},
		{Groups: []query.GroupValue{{}}, Values: values("1", "", "", "")},
		{Groups: []query.GroupValue{{Value: new("1")}}, Values: values("1", "1", "12", "7")},
	}}
	var found deals.RevenueTotals
	convert(&found, result)
	if written(found.MRR) != "51.00" || written(found.ARR) != "612.00" || written(found.TCV) != "7.00" || found.Partial {
		t.Errorf("got %+v", found)
	}
	result.Rows[1].Values = values("1", "3", "", "")
	if convert(&found, result); !found.Partial || written(found.MRR) != "51.00" {
		t.Errorf("got %+v", found)
	}
}
