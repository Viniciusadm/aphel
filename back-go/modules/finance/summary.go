package finance

import (
	"context"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/portal"
	"aphel/fault"
	"aphel/sitepack"
)

type summaryQuery struct {
	From      *string `query:"from"`
	To        *string `query:"to"`
	CompanyID *string `query:"company_id"`
}

type monthSummary struct {
	Month             string  `json:"month"`
	Receivable        float64 `json:"receivable"`
	Received          float64 `json:"received"`
	ReceivableOverdue float64 `json:"receivable_overdue"`
	Payable           float64 `json:"payable"`
	Paid              float64 `json:"paid"`
	PayableOverdue    float64 `json:"payable_overdue"`
}

func monthOf(written *string, otherwise time.Time) time.Time {
	const layout = "2006-01"
	if written == nil || len(*written) < len(layout) {
		return otherwise
	}
	if month, err := time.Parse(layout, (*written)[:len(layout)]); err == nil {
		return month
	}
	return otherwise
}

func summarize(ctx context.Context, asked *summaryQuery) ([]monthSummary, error) {
	if err := access.Require(ctx, read); err != nil {
		return nil, err
	}
	day, err := today(ctx)
	if err != nil {
		return nil, err
	}
	january := time.Date(day.Year(), time.January, 1, 0, 0, 0, 0, time.UTC)
	from, to := monthOf(asked.From, january), monthOf(asked.To, january.AddDate(0, 11, 0)).AddDate(0, 1, -1)
	company := ""
	if asked.CompanyID != nil {
		company = *asked.CompanyID
	}
	rows, err := totals(ctx, clock.Day{Time: from}, clock.Day{Time: to}, company)
	return byMonth(rows), err
}

func byMonth(rows []monthTotals) []monthSummary {
	months := []monthSummary{}
	for _, row := range rows {
		if len(months) == 0 || months[len(months)-1].Month != row.month {
			months = append(months, monthSummary{Month: row.month})
		}
		month := &months[len(months)-1]
		if row.direction == incoming {
			month.Receivable, month.Received, month.ReceivableOverdue = row.expected, row.settled, row.overdue
		} else {
			month.Payable, month.Paid, month.PayableOverdue = row.expected, row.settled, row.overdue
		}
	}
	return months
}

const receivablesKey = "receivables"

var (
	walletIcon  = "wallet"
	islands     = sitepack.CoreIslands(key, receivablesKey)
	receivables = &portal.Section{
		Info: portal.Info{
			Key: key, Label: map[string]string{"pt-BR": "Financeiro", "en": "Billing"}, Island: key + ":" + receivablesKey, Order: 30, Icon: &walletIcon,
			Roles: []portal.Role{{Key: "billing", Label: map[string]string{"pt-BR": "Financeiro", "en": "Billing"}}},
		},
		Handle: answerPortal,
	}
)

type customerList struct {
	Items []customerEntry `json:"items"`
}

func answerPortal(ctx context.Context, call *portal.Call) (any, error) {
	if call.Method != "GET" || call.Path != "" {
		return nil, fault.New(fault.NotFound, "customer_portal_section_not_found", "route not found")
	}
	day, err := today(ctx)
	if err != nil {
		return nil, err
	}
	items, err := customerEntries(ctx, call.CompanyID, clock.Day{Time: day.AddDate(-1, 0, 0)})
	return customerList{items}, err
}
