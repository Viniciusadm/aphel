package money

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"aphel/change"
	"aphel/clock"
	contract "aphel/contracts/money"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/jobs"
	"aphel/payload"
	"aphel/tenant"

	"github.com/shopspring/decimal"
)

const (
	rateKind    = "money.exchange_rate"
	rateCreated = "exchange_rate.created"
	rateUpdated = "exchange_rate.updated"
	rateDeleted = "exchange_rate.deleted"

	rateDecimals  = 10
	wholeDigits   = 14
	invalidRate   = "invalid exchange rate"
	rateProblem   = "must be a number greater than zero with at most 10 decimal places"
	dayProblem    = "must be a date in the YYYY-MM-DD format"
	recalculation = 3
)

var highestRate = decimal.New(1, wholeDigits)

type createRequest struct {
	_         payload.Strict
	Currency  string  `json:"currency"`
	Effective *string `json:"effective_date"`
	Rate      string  `json:"rate"`
}

type updateRequest struct {
	_         payload.Strict
	Effective *string `json:"effective_date"`
	Rate      *string `json:"rate"`
}

func rateMissing() error {
	return fault.New(fault.NotFound, "exchange_rate_not_found", "exchange rate was not found")
}

func rateTaken() error {
	return fault.New(fault.Conflict, "exchange_rate_exists", "the currency already has a rate on this date")
}

func normalized(value decimal.Decimal) (decimal.Decimal, bool) {
	rate := value.RoundBank(rateDecimals)
	return rate, rate.IsPositive() && rate.LessThan(highestRate)
}

func parsedRate(written string, problems *fault.Problems) decimal.Decimal {
	value, err := decimal.NewFromString(strings.TrimSpace(written))
	if err == nil && value.Equal(value.Truncate(rateDecimals)) {
		if rate, valid := normalized(value); valid {
			return rate
		}
	}
	problems.Check("rate", rateProblem)
	return decimal.Decimal{}
}

func parsedDay(written string, problems *fault.Problems) clock.Day {
	day, valid := clock.ParseDay(strings.TrimSpace(written))
	if !valid {
		problems.Check("effective_date", dayProblem)
	}
	return day
}

func (r *Rate) snapshot() []change.Field {
	if r == nil {
		return []change.Field{{Field: "currency"}, {Field: "effective_date"}, {Field: "rate"}, {Field: "source"}}
	}
	return []change.Field{
		{Field: "currency", New: r.Currency}, {Field: "effective_date", New: r.Effective.String()}, {Field: "rate", New: r.Rate.String()}, {Field: "source", New: r.Source},
	}
}

func changesBetween(before, after *Rate) (changes []change.Field) {
	old := before.snapshot()
	for index, current := range after.snapshot() {
		if old[index].New != current.New {
			changes = append(changes, change.Field{Field: current.Field, Old: old[index].New, New: current.New})
		}
	}
	return changes
}

func listRates(ctx context.Context, written string, page httpapi.Page) ([]Rate, int, error) {
	if err := reading(ctx); err != nil {
		return nil, 0, err
	}
	currency := ""
	if strings.TrimSpace(written) != "" {
		code, valid := contract.Code(written)
		if !valid {
			return nil, 0, fault.Field("invalid filter", "currency", codeProblem)
		}
		currency = code
	}
	return pageOfRates(ctx, currency, page.Size, page.Offset())
}

func showRate(ctx context.Context, written string) (*Rate, error) {
	if err := reading(ctx); err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, rateMissing()
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	rate, err := rates.Find(ctx, db, id)
	if err == nil && rate == nil {
		err = rateMissing()
	}
	return rate, err
}

func createRate(ctx context.Context, request createRequest) (*Rate, error) {
	scope, err := managing(ctx)
	if err != nil {
		return nil, err
	}
	known, err := currenciesOf(ctx)
	if err != nil {
		return nil, err
	}
	var problems fault.Problems
	rate := &Rate{ID: clock.NewID(), Effective: today(known), Source: manual, CreatedBy: &scope.UserID}
	code, valid := contract.Code(request.Currency)
	switch rate.Currency = code; {
	case !valid:
		problems.Check("currency", codeProblem)
	case code == known.Base:
		problems.Check("currency", "the base currency always has the rate 1")
	}
	if request.Effective != nil && strings.TrimSpace(*request.Effective) != "" {
		rate.Effective = parsedDay(*request.Effective, &problems)
	}
	rate.Rate = parsedRate(request.Rate, &problems)
	if err := problems.Failure(invalidRate); err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	if enabled, err := isEnabled(ctx, db, code); err != nil {
		return nil, err
	} else if !enabled {
		return nil, contract.NotEnabled(code)
	}
	if taken, err := rateDated(ctx, db, code, rate.Effective, ""); err != nil {
		return nil, err
	} else if taken != nil {
		return nil, rateTaken()
	}
	rates.Touch(rate, clock.Now(), true)
	return rate, db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := rates.Insert(ctx, tx, rate); err != nil {
			return err
		}
		if err := announce(ctx, tx, rateCreated, rate, changesBetween(nil, rate)); err != nil {
			return err
		}
		return recalculate(ctx, tx, known, rate.Currency, rate.Effective)
	})
}

func updateRate(ctx context.Context, id string, expected *time.Time, request updateRequest) (*Rate, error) {
	if _, err := managing(ctx); err != nil {
		return nil, err
	}
	current, err := showRate(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := crud.CheckVersion(expected, current.UpdatedAt.Time); err != nil {
		return nil, err
	}
	known, err := currenciesOf(ctx)
	if err != nil {
		return nil, err
	}
	var problems fault.Problems
	next := *current
	if request.Effective != nil {
		next.Effective = parsedDay(*request.Effective, &problems)
	}
	if request.Rate != nil {
		next.Rate = parsedRate(*request.Rate, &problems)
	}
	if err := problems.Failure(invalidRate); err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	moved := next.Effective != current.Effective
	if moved {
		if taken, err := rateDated(ctx, db, next.Currency, next.Effective, ""); err != nil {
			return nil, err
		} else if taken != nil {
			return nil, rateTaken()
		}
	}
	if !moved && next.Rate.Equal(current.Rate) {
		return current, nil
	}
	next.Source, next.Provider = manual, nil
	rates.Touch(&next, clock.Now(), false)
	return &next, db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := rates.Update(ctx, tx, &next); err != nil {
			return err
		}
		if err := announce(ctx, tx, rateUpdated, &next, changesBetween(current, &next)); err != nil {
			return err
		}
		return recalculate(ctx, tx, known, next.Currency, current.Effective, next.Effective)
	})
}

func deleteRate(ctx context.Context, id string) error {
	if _, err := managing(ctx); err != nil {
		return err
	}
	current, err := showRate(ctx, id)
	if err != nil {
		return err
	}
	return transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := rates.Delete(ctx, tx, current); err != nil {
			return err
		}
		if err := announce(ctx, tx, rateDeleted, current, changesBetween(current, nil)); err != nil {
			return err
		}
		return enqueue(ctx, tx, recalculationOf(&current.Currency))
	})
}

func announce(ctx context.Context, tx *database.Tx, event string, rate *Rate, changes []change.Field) error {
	return change.Record(ctx, tx, change.Mutation{
		Record: &change.Ref{Type: rateKind, ID: rate.ID}, Type: event, Changes: changes,
		Payload: map[string]any{
			"currency": rate.Currency, "effective_date": rate.Effective, "rate": rate.Rate.String(), "source": rate.Source, "provider": rate.Provider, "changes": changes,
		},
	})
}

func recalculationOf(currency *string) jobs.Job {
	return jobs.Job{Kind: contract.RecalculateJob, Payload: map[string]any{"currency": currency}, MaxAttempts: recalculation}
}

func enqueue(ctx context.Context, tx *database.Tx, job jobs.Job) error {
	_, err := jobs.Enqueue(ctx, tx, job)
	return err
}

func recalculate(ctx context.Context, tx *database.Tx, known *contract.Currencies, currency string, days ...clock.Day) error {
	if err := enqueue(ctx, tx, recalculationOf(&currency)); err != nil {
		return err
	}
	zone, valid := clock.Zone(known.Timezone)
	if !valid {
		zone = time.UTC
	}
	now := today(known)
	slices.SortFunc(days, func(left, right clock.Day) int { return left.Compare(right.Time) })
	for _, day := range slices.Compact(days) {
		if !day.After(now.Time) {
			continue
		}
		starts := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, zone).UTC()
		job := recalculationOf(&currency)
		job.RunAt, job.UniqueKey = &starts, contract.RecalculateJob+":"+currency+":"+day.String()
		if err := enqueue(ctx, tx, job); err != nil {
			return err
		}
	}
	return nil
}

func latest(anchor []Rate, day clock.Day) *Rate {
	place, exact := slices.BinarySearchFunc(anchor, day, func(rate Rate, day clock.Day) int { return cmp.Compare(rate.Effective.Unix(), day.Unix()) })
	switch {
	case len(anchor) == 0:
		return nil
	case exact || place == 0:
		return &anchor[place]
	}
	return &anchor[place-1]
}
