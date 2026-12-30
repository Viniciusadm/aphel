package money

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	contract "aphel/contracts/money"
	"aphel/contracts/webhooks"
	"aphel/field"
	"aphel/httpapi"
	"aphel/jobs"
	"aphel/module"
	"aphel/outbox"
	"aphel/record"
	"aphel/tenant"

	"github.com/shopspring/decimal"
)

const syncJob = "money.sync_rates"

var (
	rateResource     = change.PublicResource{Key: rateKind, Schema: "ExchangeRateResponse"}
	currencyResource = change.PublicResource{Key: "currency", Payload: true}
	baseResource     = change.PublicResource{Key: "currency_base", Payload: true}
)

var Module = module.Module{
	Key:         contract.Key,
	Name:        "Money",
	Description: "Enabled currencies of the organization, dated exchange rates and the conversion of amounts to the base currency",
	Permissions: []access.Definition{{Permission: contract.Read, Roles: []string{"admin", "manager", "member"}}},
	Contracts:   []module.Contract{contract.Contract},
	Tables:      []string{"money_settings", "money_exchange_rates", "money_currencies"},
	Routes:      routes,
	Jobs:        map[string]jobs.Handler{syncJob: syncDaily, contract.RecalculateJob: recalculateAll, contract.RebaseJob: finishRebase},
	Schedules:   []jobs.Schedule{{Kind: syncJob, Cron: "0 15 6 * * *", MaxAttempts: 2}},
	Consumers: []outbox.Consumer{{
		Name: "money.base_currency", Consume: followBase, Accepts: func(event string) bool { return event == "organization.updated" },
	}},
	Extensions: []any{
		contract.Converter(converter{}), contract.Rates(converter{}), convert, section,
		&webhooks.Loader{Resource: rateKind, Load: func(ctx context.Context, id string) (any, error) { return showRate(ctx, id) }},
	},
	Entities: []*record.Entity{{
		Type: rateKind, Table: "money_exchange_rates", Read: contract.Read, Title: "currency",
		Traits: record.Traits{
			record.Global: nil, record.PrimaryType: nil,
			record.PluralLabels: field.Localized("Exchange rates", "Taxas de câmbio"), record.SingularLabels: field.Localized("Exchange rate", "Taxa de câmbio"),
		},
		Fields: append([]record.Field{
			{Key: "currency", Labels: field.Localized("Currency", "Moeda"), Type: field.Text},
			{Key: "effective_date", Labels: field.Localized("Effective date", "Data de vigência"), Type: field.Date},
			{Key: "rate", Labels: field.Localized("Rate", "Taxa de câmbio"), Type: field.Number},
			{Key: "created_by", Labels: field.Localized("Created by", "Criado por"), Type: field.User},
		}, record.Timestamps()...),
	}},
	Public: []change.PublicEvent{
		{Type: rateCreated, Resource: rateResource, Description: "An exchange rate was registered, by hand or fetched from the configured provider"},
		{Type: rateUpdated, Resource: rateResource, Description: "An exchange rate changed (edited by hand or refreshed by the provider)", Previous: &change.Previous{Changes: true}},
		{Type: rateDeleted, Resource: rateResource, Description: "An exchange rate was removed", Deleted: true},
		{Type: currencyEnabled, Resource: currencyResource, Description: "A currency was enabled for the organization (`data` has `currency` and `base`)"},
		{Type: currencyDisabled, Resource: currencyResource, Description: "A currency was disabled for the organization (`data` has `currency` and `base`)"},
		{Type: ratesRebased, Resource: baseResource, Description: "The base currency of the organization changed and the stored rates were converted to it", Previous: &change.Previous{Fields: map[string]string{"base": "previous_base"}}},
	},
	Migrations: []module.Migration{
		{Version: 1, Description: "create currencies", File: "0001_create_currencies.sql"},
		{Version: 2, Description: "create currency settings", File: "0002_create_money_settings.sql"},
	},
}

type rateFilter struct {
	Currency *string `query:"currency"`
}

func routes(r *httpapi.Group) {
	r.Get("/money/currencies", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(settings(r.Context()))
	})
	r.Put("/money/currencies", answering(http.StatusOK, setCurrencies))
	r.Put("/money/currencies/provider", answering(http.StatusOK, updateProvider))
	r.Get("/money/currencies/rates", answerRates)
	r.Post("/money/currencies/rates", answering(http.StatusCreated, createRate))
	r.Post("/money/currencies/rates/sync", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(syncNow(r.Context()))
	})
	r.Get("/money/currencies/rates/{rate_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(showRate(r.Context(), r.PathValue("rate_id")))
	})
	r.Patch("/money/currencies/rates/{rate_id}", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		return answering(http.StatusOK, func(ctx context.Context, request updateRequest) (*Rate, error) {
			return updateRate(ctx, r.PathValue("rate_id"), expected, request)
		})(w, r)
	})
	r.Delete("/money/currencies/rates/{rate_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, deleteRate(r.Context(), r.PathValue("rate_id")))
	})
}

func answering[I, O any](status int, act func(context.Context, I) (O, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[I](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, status)(act(r.Context(), request))
	}
}

func answerRates(w http.ResponseWriter, r *http.Request) error {
	page, err := httpapi.Pagination(r)
	if err != nil {
		return err
	}
	query, err := httpapi.Query[rateFilter](r)
	if err != nil {
		return err
	}
	found, total, err := listRates(r.Context(), httpapi.Trimmed(query.Currency), page)
	if err != nil {
		return err
	}
	return httpapi.AnswerPage(w, page, total, found)
}

func recalculateAll(ctx context.Context, job jobs.Reserved) error {
	var sent struct {
		Currency *string `json:"currency"`
	}
	if err := json.Unmarshal(job.Payload, &sent); err != nil {
		return err
	}
	var currency *string
	if sent.Currency != nil {
		if code, valid := contract.Code(*sent.Currency); valid {
			currency = &code
		}
	}
	return eachSource(ctx, func(source contract.Recalculation) error {
		if source.Recalculate == nil {
			return nil
		}
		return source.Recalculate(ctx, currency)
	})
}

func finishRebase(ctx context.Context, job jobs.Reserved) error {
	var sent struct {
		Factor string `json:"factor"`
	}
	if err := json.Unmarshal(job.Payload, &sent); err != nil {
		return err
	}
	factor, err := decimal.NewFromString(sent.Factor)
	if err != nil {
		return nil
	}
	return eachSource(ctx, func(source contract.Recalculation) error {
		if source.Rebased == nil {
			return nil
		}
		return source.Rebased(ctx, factor)
	})
}

func eachSource(ctx context.Context, run func(contract.Recalculation) error) error {
	sources, err := module.Extensions[contract.Recalculation](ctx)
	if err != nil {
		return err
	}
	for _, source := range sources {
		if err := run(source); err != nil {
			return err
		}
	}
	return nil
}

func followBase(ctx context.Context, event change.Event) error {
	var sent struct {
		Changed []string `json:"changed_fields"`
	}
	if err := json.Unmarshal(event.Payload, &sent); err != nil || !slices.Contains(sent.Changed, "currency") {
		return nil
	}
	rebased, err := rebase(change.By(ctx, event.Actor))
	if err != nil || rebased {
		return err
	}
	_, err = jobs.EnqueueNow(ctx, recalculationOf(nil))
	return err
}

type converter struct{}

func (converter) Conversion(ctx context.Context, currency string) (contract.Conversion, error) {
	known, err := currenciesOf(ctx)
	if err != nil {
		return contract.Conversion{}, err
	}
	found := contract.Conversion{Base: known.Base, Currency: currency, Enabled: true}
	if known.Base == currency {
		one := decimal.NewFromInt(1)
		found.Rate = &one
		return found, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return found, err
	}
	if found.Enabled, err = isEnabled(ctx, db, currency); err != nil {
		return found, err
	}
	rate, err := rateOn(ctx, currency, today(known))
	if rate != nil {
		found.Rate = &rate.Rate
	}
	return found, err
}

func (converter) Enabled(ctx context.Context, currency string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	return isEnabled(ctx, db, currency)
}

func (converter) Currencies(ctx context.Context) (*contract.Currencies, error) {
	return findCurrencies(ctx)
}

func (converter) RateOn(ctx context.Context, currency string, day clock.Day) (*decimal.Decimal, error) {
	rate, err := rateOn(ctx, currency, day)
	if err != nil || rate == nil {
		return nil, err
	}
	return &rate.Rate, nil
}
