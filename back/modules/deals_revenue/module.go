package deals_revenue

import (
	"aphel/contracts/deals"
	lines "aphel/contracts/line_items"
	"aphel/module"
)

var Module = module.Module{
	Key:         "deals_revenue",
	Name:        "Deal revenue",
	Description: "Recurring revenue projections for deals",
	Requires:    []string{deals.Key, lines.Key},
	Extensions:  []any{deals.RevenueCalculator(project), deals.RevenueSummary(summary{}), widget},
}
