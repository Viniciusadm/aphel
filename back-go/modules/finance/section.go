package finance

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/payload"
	"aphel/portable"
)

const (
	plansSection = "finance_plans"
	mostPlans    = 50
	usualDay     = 10
	usualAhead   = 10
	farthest     = 60

	longestPlanName  = 150
	longestFieldName = 64
)

type packagePlan struct {
	_           payload.Strict
	Name        string  `json:"name"`
	AmountField string  `json:"amount_field"`
	DayField    *string `json:"day_field,omitempty"`
	DefaultDay  int64   `json:"default_day,default"`
	DaysAhead   int64   `json:"days_ahead,default"`
}

func (p *packagePlan) Defaults() { p.DefaultDay, p.DaysAhead = usualDay, usualAhead }

func (p *packagePlan) snapshot() configuration.Snapshot {
	return configuration.Snapshot{
		{Name: "amount_field", Value: p.AmountField}, {Name: "day_field", Value: p.DayField}, {Name: "default_day", Value: p.DefaultDay}, {Name: "days_ahead", Value: p.DaysAhead},
	}
}

func (p *plan) portable() packagePlan {
	return packagePlan{Name: p.Name, AmountField: p.AmountField, DayField: p.DayField, DefaultDay: p.DefaultDay, DaysAhead: p.DaysAhead}
}

var section = &portable.Section[[]packagePlan]{Name: plansSection, Place: 80, Read: exported, Check: checkPlans, Steps: planSteps}

func exported(ctx context.Context) (any, error) {
	known, err := activePlans(ctx)
	if err != nil || len(known) == 0 {
		return nil, err
	}
	written := make([]packagePlan, len(known))
	for index := range known {
		written[index] = known[index].portable()
	}
	return written, nil
}

func checkPlans(_ context.Context, _ *configuration.Package, content []packagePlan, issues *portable.Issues) error {
	if len(content) > mostPlans {
		issues.Add("", "too_many_plans", fmt.Sprintf("a package can have at most %d recurrence plans", mostPlans))
	}
	names := map[string]bool{}
	for index := range content {
		content[index].check(strconv.Itoa(index)+".", names, issues)
	}
	return nil
}

func (p *packagePlan) check(path string, names map[string]bool, issues *portable.Issues) {
	if strings.TrimSpace(p.Name) == "" || utf8.RuneCountInString(p.Name) > longestPlanName {
		issues.Add(path+"name", "invalid_name", fmt.Sprintf("must have between 1 and %d characters", longestPlanName))
	} else if names[p.Name] {
		issues.Add(path+"name", "duplicated_plan", "this name is used twice")
	}
	names[p.Name] = true
	if strings.TrimSpace(p.AmountField) == "" || len(p.AmountField) > longestFieldName {
		issues.Add(path+"amount_field", "invalid_field", "choose a field key")
	}
	if p.DefaultDay < 1 || p.DefaultDay > 31 {
		issues.Add(path+"default_day", "invalid_day", "must be between 1 and 31")
	}
	if p.DaysAhead < 0 || p.DaysAhead > farthest {
		issues.Add(path+"days_ahead", "invalid_days", fmt.Sprintf("must be between 0 and %d", farthest))
	}
}

func planSteps(ctx context.Context, _ *configuration.Package, content []packagePlan, _ time.Time) ([]portable.Step, error) {
	existing, err := activePlans(ctx)
	if err != nil {
		return nil, err
	}
	steps := make([]portable.Step, len(content))
	for index := range content {
		entry := &content[index]
		next := plan{ID: clock.NewID(), Name: entry.Name, AmountField: entry.AmountField, DayField: entry.DayField, DefaultDay: entry.DefaultDay, DaysAhead: entry.DaysAhead}
		item := configuration.NewItem(plansSection, "finance_plan", entry.Name, entry.Name)
		if place := slices.IndexFunc(existing, func(known plan) bool { return known.Name == entry.Name }); place < 0 {
			item = item.Created(entry.snapshot().New())
		} else {
			known := &existing[place]
			current := known.portable()
			item = item.Compared(configuration.Diff(current.snapshot(), entry.snapshot()))
			next.ID, next.CategoryID, next.AccountID = known.ID, known.CategoryID, known.AccountID
		}
		steps[index] = portable.Step{Item: item, Write: func(ctx context.Context, tx *database.Tx, _ *configuration.Run) error { return next.save(ctx, tx) }}
	}
	return steps, nil
}
