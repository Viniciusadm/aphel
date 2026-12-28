package money

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	contract "aphel/contracts/money"
	"aphel/database"
	"aphel/fault"
	"aphel/payload"
	"aphel/tenant"
)

const (
	currencyEnabled  = "currency.enabled"
	currencyDisabled = "currency.disabled"
	providerUpdated  = "currency.provider_updated"

	mostCurrencies = 30
	longestURL     = 255
	codeProblem    = "must be an ISO 4217 code with three letters"
)

var providers = []string{manual, frankfurter}

type currencyView struct {
	Code      string        `json:"code"`
	Base      bool          `json:"is_base"`
	EnabledAt *clock.Moment `json:"enabled_at"`
	Current   *Rate         `json:"current_rate"`
}

type settingsView struct {
	Base       string            `json:"base"`
	Today      clock.Day         `json:"today"`
	Currencies []currencyView    `json:"currencies"`
	Provider   *providerSettings `json:"provider"`
}

type currenciesRequest struct {
	_          payload.Strict
	Currencies []string `json:"currencies"`
}

type providerRequest struct {
	_        payload.Strict
	Provider string  `json:"provider"`
	URL      *string `json:"url"`
}

func reading(ctx context.Context) error {
	scope, err := access.From(ctx)
	if err != nil || scope.Has(access.SettingsManage) {
		return err
	}
	return scope.Require(contract.Read)
}

func managing(ctx context.Context) (*access.Scope, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	return scope, scope.Require(access.SettingsManage)
}

func settings(ctx context.Context) (*settingsView, error) {
	if err := reading(ctx); err != nil {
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
	view := &settingsView{Base: known.Base, Today: today(known), Currencies: []currencyView{{Code: known.Base, Base: true}}}
	var current map[string]*Rate
	if len(enabled) > 0 {
		if current, err = currentRates(ctx, view.Today); err != nil {
			return nil, err
		}
	}
	for index := range enabled {
		currency := &enabled[index]
		view.Currencies = append(view.Currencies, currencyView{Code: currency.code, EnabledAt: &currency.at, Current: current[currency.code]})
	}
	view.Provider, err = providerOf(ctx)
	return view, err
}

func requested(written []string, base string) ([]string, error) {
	var problems fault.Problems
	var codes []string
	for index, text := range written {
		code, valid := contract.Code(text)
		switch {
		case !valid:
			problems.Check("currencies."+strconv.Itoa(index), codeProblem)
		case code != base:
			codes = append(codes, code)
		}
	}
	slices.Sort(codes)
	codes = slices.Compact(codes)
	if len(codes) > mostCurrencies {
		problems.Check("currencies", fmt.Sprintf("at most %d currencies can be enabled", mostCurrencies))
	}
	return codes, problems.Failure("invalid currencies")
}

func without(codes, known []string) []string {
	return slices.DeleteFunc(slices.Clone(codes), func(code string) bool { return slices.Contains(known, code) })
}

func setCurrencies(ctx context.Context, request currenciesRequest) (*settingsView, error) {
	scope, err := managing(ctx)
	if err != nil {
		return nil, err
	}
	known, err := currenciesOf(ctx)
	if err != nil {
		return nil, err
	}
	wanted, err := requested(request.Currencies, known.Base)
	if err != nil {
		return nil, err
	}
	enabled, err := enabledCurrencies(ctx, known.Base)
	if err != nil {
		return nil, err
	}
	current := make([]string, len(enabled))
	for index := range enabled {
		current[index] = enabled[index].code
	}
	added, removed := without(wanted, current), without(current, wanted)
	if len(added)+len(removed) == 0 {
		return settings(ctx)
	}
	err = transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		for _, code := range added {
			if err := enable(ctx, tx, code, &scope.UserID, clock.Now()); err != nil {
				return err
			}
			if err := toggled(ctx, tx, code, known.Base, true); err != nil {
				return err
			}
		}
		for _, code := range removed {
			if err := disable(ctx, tx, code); err != nil {
				return err
			}
			if err := toggled(ctx, tx, code, known.Base, false); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return settings(ctx)
}

func transaction(ctx context.Context, work func(context.Context, *database.Tx) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, work)
}

func toggled(ctx context.Context, tx *database.Tx, code, base string, on bool) error {
	event := currencyDisabled
	if on {
		event = currencyEnabled
	}
	return change.Record(ctx, tx, change.Mutation{
		Type: event, Payload: map[string]any{"currency": code, "base": base},
		Changes: []change.Field{{Field: "currencies." + code, Old: !on, New: on}},
	})
}

func updateProvider(ctx context.Context, request providerRequest) (*settingsView, error) {
	scope, err := managing(ctx)
	if err != nil {
		return nil, err
	}
	chosen, err := chosenProvider(&request)
	if err != nil {
		return nil, err
	}
	current, err := providerOf(ctx)
	if err != nil {
		return nil, err
	}
	changes := providerChanges(current, chosen)
	if len(changes) == 0 {
		return settings(ctx)
	}
	err = transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := saveProvider(ctx, tx, chosen, scope); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{Type: providerUpdated, Payload: map[string]any{"provider": chosen.Provider, "url": chosen.URL}, Changes: changes})
	})
	if err != nil {
		return nil, err
	}
	return settings(ctx)
}

func chosenProvider(request *providerRequest) (*providerSettings, error) {
	var problems fault.Problems
	chosen := &providerSettings{Provider: strings.ToLower(strings.TrimSpace(request.Provider))}
	if !slices.Contains(providers, chosen.Provider) {
		problems.Check("provider", "must be one of "+strings.Join(providers, ", "))
	}
	if request.URL != nil {
		if url := strings.TrimRight(strings.TrimSpace(*request.URL), "/"); url != "" {
			chosen.URL = &url
			if len(url) > longestURL || !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") {
				problems.Check("url", fmt.Sprintf("must be an http(s) address with at most %d characters", longestURL))
			}
		}
	}
	return chosen, problems.Failure("invalid exchange rate provider")
}

func providerChanges(before, after *providerSettings) (changes []change.Field) {
	if before.Provider != after.Provider {
		changes = append(changes, change.Field{Field: "rates_provider", Old: before.Provider, New: after.Provider})
	}
	if (before.URL == nil) != (after.URL == nil) || before.URL != nil && *before.URL != *after.URL {
		changes = append(changes, change.Field{Field: "rates_url", Old: before.URL, New: after.URL})
	}
	return changes
}
