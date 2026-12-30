package finance

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/jobs"
	"aphel/native"
	"aphel/query"
	"aphel/record"
	"aphel/records"
	"aphel/text"
)

const (
	dailyJob      = "finance.daily"
	companyPage   = 200
	mostCompanies = 20_000
	coveredMonths = 2
)

func daily(ctx context.Context, _ jobs.Reserved) error {
	created, err := generate(ctx)
	if err != nil {
		return err
	}
	overdue, err := flagOverdue(ctx)
	if err == nil && (created > 0 || overdue > 0) {
		slog.InfoContext(ctx, "finance daily run", "created", created, "overdue", overdue)
	}
	return err
}

func number(written any) (float64, bool) {
	switch known := written.(type) {
	case nil:
		return 0, false
	case string:
		value, err := strconv.ParseFloat(strings.TrimSpace(strings.ReplaceAll(known, ",", ".")), 64)
		return value, err == nil
	default:
		value, err := strconv.ParseFloat(fmt.Sprint(known), 64)
		return value, err == nil
	}
}

func monthDay(month time.Time, day int64) clock.Day {
	last := month.AddDate(0, 1, -1).Day()
	return clock.Day{Time: month.AddDate(0, 0, min(int(max(day, 1)), last)-1)}
}

type bill struct {
	month, due clock.Day
	amount     float64
}

func (p *plan) bills(custom record.Values, today clock.Day) []bill {
	amount, valid := number(custom[p.AmountField])
	if !valid || !(amount > 0) {
		return nil
	}
	day := p.DefaultDay
	if p.DayField != nil {
		if chosen, valid := number(custom[*p.DayField]); valid {
			day = int64(math.Round(chosen))
		}
	}
	var due []bill
	first := today.AddDate(0, 0, 1-today.Day())
	for ahead := range coveredMonths {
		month := first.AddDate(0, ahead, 0)
		on := monthDay(month, day)
		if !on.Before(today.Time) && !on.After(today.AddDate(0, 0, int(p.DaysAhead))) {
			due = append(due, bill{clock.Day{Time: month}, on, amount})
		}
	}
	return due
}

func companies(ctx context.Context) (known []record.Values, err error) {
	for len(known) < mostCompanies {
		page, _, err := records.Rows(ctx, crm.Company, &query.Query{Archived: query.WithoutArchived, Offset: len(known), Limit: companyPage})
		if err != nil {
			return nil, err
		}
		if known = append(known, page...); len(page) < companyPage {
			break
		}
	}
	return known, nil
}

func (p *plan) values(company record.Values, due *bill) record.Values {
	name, _ := company[nameField].(string)
	written := fmt.Sprintf("%s %02d/%d · %s", p.Name, due.month.Month(), due.month.Year(), name)
	return record.Values{
		nameField: text.Cut(written, longestName), "direction": incoming, "company_id": company["id"], "category_id": optional(p.CategoryID), "account_id": optional(p.AccountID),
		amountField: decimal.NewFromFloat(due.amount).Round(2).InexactFloat64(), "due_on": due.due.String(), "competence": due.month.String(), "plan_id": p.ID,
	}
}

func optional(id *string) any {
	if id == nil {
		return nil
	}
	return *id
}

func generate(ctx context.Context) (created int, err error) {
	plans, err := activePlans(ctx)
	if err != nil || len(plans) == 0 {
		return 0, err
	}
	day, err := today(ctx)
	if err != nil {
		return 0, err
	}
	known, err := companies(ctx)
	if err != nil {
		return 0, err
	}
	already, err := billedSince(ctx, clock.Day{Time: day.AddDate(0, 0, 1-day.Day())})
	if err != nil {
		return 0, err
	}
	entity, err := native.EntityOf(ctx, entryType)
	if err != nil {
		return 0, err
	}
	for place := range plans {
		one := &plans[place]
		for _, company := range known {
			id, _ := company["id"].(string)
			custom, _ := company["custom_fields"].(record.Values)
			for _, due := range one.bills(custom, day) {
				if already[billed{one.ID, id, due.month.String()}] {
					continue
				}
				if _, err := records.Create(ctx, entity, &records.Input{Values: one.values(company, &due), Custom: record.Values{}}); err != nil {
					slog.WarnContext(ctx, "could not create a recurring entry", "plan_id", one.ID, "company_id", id, "error", err)
					continue
				}
				created++
			}
		}
	}
	return created, nil
}
