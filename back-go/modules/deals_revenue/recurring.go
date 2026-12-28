package deals_revenue

import (
	"time"

	"aphel/contracts/deals"
	lines "aphel/contracts/line_items"
	"aphel/period"

	"github.com/shopspring/decimal"
)

const (
	usualTerm     = 12
	monthsPerYear = 12
)

type totals struct {
	monthly, contract decimal.Decimal
	term              int
}

func termOf(item *lines.Item) int {
	if item.Line.TermMonths == nil {
		return usualTerm
	}
	return max(*item.Line.TermMonths, 1)
}

func sum(items []lines.Item) (found totals) {
	for index := range items {
		item := &items[index]
		months := item.Line.Recurrence.Months()
		if months == 0 {
			found.contract = found.contract.Add(item.Total)
			continue
		}
		every, term := decimal.NewFromInt(months), termOf(item)
		found.monthly = found.monthly.Add(item.Total.Div(every))
		found.contract = found.contract.Add(item.Total.Mul(decimal.NewFromInt(int64(term))).Div(every))
		found.term = max(found.term, term)
	}
	return found
}

func rounded(value decimal.Decimal) *decimal.Decimal {
	if normal, valid := lines.NormalizeMoney(value); valid {
		return &normal
	}
	return nil
}

func project(revenue *deals.Revenue, items []lines.Item, wonOn *time.Time) {
	revenue.MRR, revenue.ARR, revenue.TCV = nil, nil, nil
	if len(items) == 0 {
		return
	}
	found := sum(items)
	revenue.TCV = rounded(found.contract)
	if found.term == 0 {
		return
	}
	if revenue.MRR = rounded(found.monthly); revenue.MRR != nil {
		revenue.ARR = rounded(revenue.MRR.Mul(decimal.NewFromInt(monthsPerYear)))
	}
	if revenue.ContractStart == nil {
		revenue.ContractStart = wonOn
	}
	if start := revenue.ContractStart; start != nil {
		end := period.AddMonths(*start, found.term).AddDate(0, 0, -1)
		revenue.ContractEnd = &end
	}
}
