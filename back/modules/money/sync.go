package money

import (
	"context"
	"log/slog"

	"aphel/change"
	"aphel/clock"
	contract "aphel/contracts/money"
	"aphel/database"
	"aphel/fault"
	"aphel/jobs"

	"github.com/shopspring/decimal"
)

const (
	ratesRebased  = "exchange_rate.rebased"
	notConfigured = "exchange_rate_provider_not_configured"
)

type syncView struct {
	Provider   string    `json:"provider"`
	Effective  clock.Day `json:"effective_date"`
	Created    []string  `json:"created"`
	Updated    []string  `json:"updated"`
	Unchanged  []string  `json:"unchanged"`
	KeptManual []string  `json:"kept_manual"`
	Failed     []string  `json:"failed"`
}

func syncNow(ctx context.Context) (*syncView, error) {
	if _, err := managing(ctx); err != nil {
		return nil, err
	}
	chosen, err := providerOf(ctx)
	if err != nil {
		return nil, err
	}
	if chosen.address() == "" {
		return nil, fault.New(fault.Validation, notConfigured, "no exchange rate provider is configured")
	}
	return synchronize(ctx, chosen)
}

func synchronize(ctx context.Context, chosen *providerSettings) (*syncView, error) {
	if _, err := rebase(ctx); err != nil {
		return nil, err
	}
	known, err := currenciesOf(ctx)
	if err != nil {
		return nil, err
	}
	enabled, err := enabledCurrencies(ctx, known.Base)
	if err != nil {
		return nil, err
	}
	view := &syncView{Provider: chosen.Provider, Effective: today(known), Created: []string{}, Updated: []string{}, Unchanged: []string{}, KeptManual: []string{}, Failed: []string{}}
	for _, currency := range enabled {
		fetched, err := fetchRate(ctx, chosen.address(), known.Base, currency.code)
		if err != nil {
			slog.WarnContext(ctx, "exchange rate provider failed", "provider", chosen.Provider, "currency", currency.code, "error", err)
		}
		rate, valid := normalized(fetched)
		if err != nil || !valid {
			view.Failed = append(view.Failed, currency.code)
			continue
		}
		if err := view.keep(ctx, currency.code, rate); err != nil {
			return nil, err
		}
	}
	return view, markSynced(ctx)
}

func (v *syncView) keep(ctx context.Context, currency string, rate decimal.Decimal) error {
	return transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		current, err := rateDated(ctx, tx, currency, v.Effective, " FOR UPDATE")
		if err != nil {
			return err
		}
		switch {
		case current != nil && current.Source == manual:
			v.KeptManual = append(v.KeptManual, currency)
			return nil
		case current != nil && current.Rate.Equal(rate):
			v.Unchanged = append(v.Unchanged, currency)
			return nil
		}
		next, event, write := &Rate{ID: clock.NewID(), Currency: currency, Effective: v.Effective, Source: integration}, rateCreated, rates.Insert
		if current != nil {
			copied := *current
			next, event, write = &copied, rateUpdated, rates.Update
			v.Updated = append(v.Updated, currency)
		} else {
			v.Created = append(v.Created, currency)
		}
		next.Rate, next.Provider = rate, &v.Provider
		rates.Touch(next, clock.Now(), current == nil)
		if err := write(ctx, tx, next); err != nil {
			return err
		}
		if err := announce(ctx, tx, event, next, changesBetween(current, next)); err != nil {
			return err
		}
		return enqueue(ctx, tx, recalculationOf(&currency))
	})
}

func syncDaily(ctx context.Context, _ jobs.Reserved) error {
	if _, err := rebase(ctx); err != nil {
		return err
	}
	chosen, err := providerOf(ctx)
	if err != nil || chosen.address() == "" {
		return err
	}
	if known, err := findCurrencies(ctx); err != nil || known == nil {
		return err
	}
	view, err := synchronize(ctx, chosen)
	if err == nil && len(view.Failed) > 0 {
		slog.WarnContext(ctx, "some exchange rates could not be fetched", "provider", view.Provider, "failed", view.Failed)
	}
	return err
}

func rebase(ctx context.Context) (rebased bool, err error) {
	return rebased, transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		stored, base, err := lockBase(ctx, tx)
		if err != nil || base == nil || stored != nil && *stored == *base {
			return err
		}
		if stored != nil {
			rebased = true
			if err := convertAll(ctx, tx, *stored, *base); err != nil {
				return err
			}
		}
		return saveBase(ctx, tx, *base)
	})
}

type conversion struct {
	previous, base string
	anchor         []Rate
	removed        []string
	created        []Rate
	changed        []Rate
	converted      int
}

func planConversion(known []Rate, previous, base string) *conversion {
	plan := &conversion{previous: previous, base: base}
	for _, rate := range known {
		if rate.Currency == base {
			plan.anchor = append(plan.anchor, rate)
		}
	}
	for _, rate := range known {
		if rate.Currency == previous || rate.Currency == base {
			plan.removed = append(plan.removed, rate.ID)
		}
		switch rate.Currency {
		case previous:
		case base:
			if inverse, valid := divided(decimal.NewFromInt(1), rate.Rate); valid {
				rate.ID, rate.Currency, rate.Rate = clock.NewID(), previous, inverse
				plan.created = append(plan.created, rate)
			}
		default:
			plan.convert(rate)
		}
	}
	return plan
}

func (c *conversion) convert(rate Rate) {
	anchor := latest(c.anchor, rate.Effective)
	if anchor == nil {
		c.removed = append(c.removed, rate.ID)
		return
	}
	converted, valid := divided(rate.Rate, anchor.Rate)
	if !valid {
		c.removed = append(c.removed, rate.ID)
		return
	}
	c.converted++
	if !converted.Equal(rate.Rate) {
		rate.Rate = converted
		c.changed = append(c.changed, rate)
	}
}

func divided(amount, by decimal.Decimal) (decimal.Decimal, bool) {
	quotient, valid := contract.Divide(amount, by)
	if !valid {
		return quotient, false
	}
	return normalized(quotient)
}

func convertAll(ctx context.Context, tx *database.Tx, previous, base string) error {
	known, err := rates.Select(ctx, tx, "ORDER BY currency, effective_date FOR UPDATE")
	if err != nil {
		return err
	}
	plan, now := planConversion(known, previous, base), clock.Now()
	if err := removeRates(ctx, tx, plan.removed); err != nil {
		return err
	}
	for index := range plan.created {
		rates.Touch(&plan.created[index], now, true)
		if err := rates.Insert(ctx, tx, &plan.created[index]); err != nil {
			return err
		}
	}
	for index := range plan.changed {
		rates.Touch(&plan.changed[index], now, false)
		if err := rates.Update(ctx, tx, &plan.changed[index]); err != nil {
			return err
		}
	}
	if enabled, err := isEnabled(ctx, tx, previous); err != nil {
		return err
	} else if !enabled {
		if err := enable(ctx, tx, previous, nil, now); err != nil {
			return err
		}
		if err := toggled(ctx, tx, previous, base, true); err != nil {
			return err
		}
	}
	return plan.announce(ctx, tx)
}

func (c *conversion) announce(ctx context.Context, tx *database.Tx) error {
	err := change.Record(ctx, tx, change.Mutation{
		Type:    ratesRebased,
		Payload: map[string]any{"previous_base": c.previous, "base": c.base, "converted": c.converted, "created": len(c.created), "removed": len(c.removed)},
		Changes: []change.Field{
			{Field: "rates_base", Old: c.previous, New: c.base}, {Field: "rates_converted", New: c.converted}, {Field: "rates_removed", New: len(c.removed)},
		},
	})
	if err != nil {
		return err
	}
	if anchor := latest(c.anchor, clock.DayOf(clock.Now())); anchor != nil {
		if factor, valid := contract.Divide(decimal.NewFromInt(1), anchor.Rate); valid {
			if err := enqueue(ctx, tx, jobs.Job{Kind: contract.RebaseJob, Payload: map[string]any{"factor": factor.String()}, MaxAttempts: 1}); err != nil {
				return err
			}
		}
	}
	return enqueue(ctx, tx, recalculationOf(nil))
}
