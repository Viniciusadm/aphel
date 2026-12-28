package deals

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/deals"
	lines "aphel/contracts/line_items"
	"aphel/contracts/money"
	"aphel/database"
	"aphel/jobs"
	"aphel/module"
	"aphel/outbox"
	"aphel/record"

	"github.com/shopspring/decimal"
)

var tracked = []string{"activity.created", "activity.updated", "activity.completed", "activity.reopened"}

var activityConsumer = outbox.Consumer{
	Name: "deals.last_activity", Consume: touchLinked,
	Accepts: func(event string) bool { return slices.Contains(tracked, event) },
}

var historyConsumer = outbox.Consumer{
	Name: "reports.deal_stage_history", Consume: recordHistory,
	Accepts: func(event string) bool { return event == deals.Created || event == stageEvent },
}

type link struct {
	Type string `json:"record_type"`
	ID   string `json:"record_id"`
}

func linkedDeals(content json.RawMessage) (found []string, at *time.Time) {
	var written struct {
		link
		Links      []link  `json:"links"`
		OccurredAt *string `json:"occurred_at"`
	}
	if json.Unmarshal(content, &written) != nil {
		return nil, nil
	}
	for _, subject := range append([]link{written.link}, written.Links...) {
		if id, valid := clock.ParseID(subject.ID); valid && subject.Type == kind && !slices.Contains(found, id) {
			found = append(found, id)
		}
	}
	if written.OccurredAt != nil {
		if moment, err := time.Parse(time.RFC3339Nano, *written.OccurredAt); err == nil {
			moment = moment.UTC()
			at = &moment
		}
	}
	slices.Sort(found)
	return found, at
}

func touchLinked(ctx context.Context, event change.Event) error {
	linked, at := linkedDeals(event.Payload)
	if at == nil {
		at = &event.OccurredAt
	}
	for _, id := range linked {
		if err := touchActivity(ctx, id, *at); err != nil {
			return err
		}
	}
	return nil
}

func recordHistory(ctx context.Context, event change.Event) error {
	var written struct {
		Stage, From, To *struct {
			ID string `json:"id"`
		}
	}
	if event.Record == nil || event.Record.Type != kind || json.Unmarshal(event.Payload, &written) != nil {
		return nil
	}
	if event.Type == deals.Created {
		if written.Stage == nil {
			return nil
		}
		return recordInitialStage(ctx, event.Record.ID, written.Stage.ID)
	}
	if written.To == nil {
		return nil
	}
	var from *string
	if written.From != nil {
		from = &written.From.ID
		if err := recordInitialStage(ctx, event.Record.ID, *from); err != nil {
			return err
		}
	}
	return recordTransition(ctx, event.ID, event.Record.ID, from, written.To.ID, event.OccurredAt)
}

var recalculation = money.Recalculation{Recalculate: recalculate, Rebased: rebased}

func recalculate(ctx context.Context, currency *string) error {
	rates, err := module.Require[money.Rates](ctx, "money_unavailable", "money is unavailable")
	if err != nil {
		return err
	}
	known, err := rates.Currencies(ctx)
	if err != nil || known == nil {
		return err
	}
	var codes []string
	if currency != nil {
		codes = []string{*currency}
	} else if codes, err = openCurrencies(ctx); err != nil {
		return err
	}
	items, hasItems, err := module.Provider[lines.Lines](ctx)
	if err != nil {
		return err
	}
	today := money.Today(known.Timezone, clock.Now())
	for _, code := range codes {
		one := decimal.NewFromInt(1)
		rate := &one
		if code != known.Base {
			if rate, err = rates.RateOn(ctx, code, today); err != nil {
				return err
			}
		}
		err := inTransaction(ctx, func(ctx context.Context, tx *database.Tx) error {
			if err := applyOpenRate(ctx, tx, code, rate); err != nil || !hasItems {
				return err
			}
			ids, err := financials{}.OpenIDs(ctx, tx, code)
			if err != nil {
				return err
			}
			for _, id := range ids {
				if err := items.SyncRate(ctx, tx, change.Ref{Type: kind, ID: id}, rate); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func rebased(ctx context.Context, factor decimal.Decimal) error {
	items, found, err := module.Provider[lines.Lines](ctx)
	if err != nil {
		return err
	}
	if found {
		ids, err := completedIDs(ctx)
		if err != nil {
			return err
		}
		err = inTransaction(ctx, func(ctx context.Context, tx *database.Tx) error {
			for _, id := range ids {
				if err := items.Rebase(ctx, tx, change.Ref{Type: kind, ID: id}, factor); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return rebaseCompleted(ctx, factor)
}

var projection = &lines.Projection{RecordType: kind, Apply: project}

func project(ctx context.Context, tx *database.Tx, totals *lines.TotalsChanged) error {
	if totals.Mode == lines.FromItems {
		if err := projectAmount(ctx, tx, totals); err != nil {
			return err
		}
	}
	calculate, found, err := module.Provider[deals.RevenueCalculator](ctx)
	if err != nil || !found {
		return err
	}
	current, err := financials{}.LockRevenue(ctx, tx, totals.Record.ID)
	if err != nil {
		return err
	}
	if current == nil {
		return missing()
	}
	revenue := current.Revenue
	calculate(&revenue, totals.Items, current.WonOn)
	changes := revenueChanges(&current.Revenue, &revenue)
	if len(changes) == 0 {
		return nil
	}
	if err := (financials{}).SaveRevenue(ctx, tx, totals.Record.ID, &revenue, totals.At); err != nil {
		return err
	}
	return change.Record(ctx, tx, change.Mutation{Record: &totals.Record, Type: updatedEvent, Payload: changesPayload(changes, "items"), Changes: changes})
}

func projectAmount(ctx context.Context, tx *database.Tx, totals *lines.TotalsChanged) error {
	current, err := financials{}.LockAmount(ctx, tx, totals.Record.ID)
	if err != nil {
		return err
	}
	if current == nil {
		return missing()
	}
	total := lines.Total(totals.Items)
	if equal(current.Amount, &total) {
		return nil
	}
	if err := (financials{}).SetAmount(ctx, tx, totals.Record.ID, total, totals.At); err != nil {
		return err
	}
	before, after := numberJSON(current.Amount), numberJSON(&total)
	return change.Record(ctx, tx, change.Mutation{
		Record: &totals.Record, Type: amountEvent, Payload: map[string]any{"old": before, "new": after, "currency": current.Currency, "source": "items"},
		Changes: []change.Field{{Field: amountField, Old: before, New: after}},
	})
}

func revenueValues(revenue *deals.Revenue) record.Values {
	return record.Values{
		recurringField: numberJSON(revenue.MRR), annualField: numberJSON(revenue.ARR), contractField: numberJSON(revenue.TCV),
		contractStartField: dayText(revenue.ContractStart), contractEndField: dayText(revenue.ContractEnd),
	}
}

func revenueChanges(before, after *deals.Revenue) []change.Field {
	old, now := revenueValues(before), revenueValues(after)
	var changes []change.Field
	for _, key := range []string{recurringField, annualField, contractField, contractStartField, contractEndField} {
		if old[key] != now[key] {
			changes = append(changes, change.Field{Field: key, Old: old[key], New: now[key]})
		}
	}
	return changes
}

func recalculateEverything(ctx context.Context) error {
	_, err := jobs.EnqueueNow(ctx, jobs.Job{Kind: money.RecalculateJob, Payload: map[string]any{"currency": nil}, MaxAttempts: 3})
	return err
}
