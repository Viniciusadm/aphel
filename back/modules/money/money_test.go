package money

import (
	"slices"
	"testing"

	"aphel/clock"
	"aphel/fault"

	"github.com/shopspring/decimal"
)

func rate(currency, day, value string) Rate {
	effective, _ := clock.ParseDay(day)
	return Rate{ID: currency + day, Currency: currency, Effective: effective, Rate: decimal.RequireFromString(value), Source: manual}
}

func TestParsedRate(t *testing.T) {
	for written, valid := range map[string]bool{"5.43": true, " 1e2 ": true, "0": false, "-1": false, "x": false, "0.12345678901": false, "0.12345678900": true, "100000000000000": false, "99999999999999": true} {
		var problems fault.Problems
		if parsedRate(written, &problems); (len(problems) == 0) != valid {
			t.Error(written)
		}
	}
}

func TestLatest(t *testing.T) {
	anchor := []Rate{rate("USD", "2026-01-10", "5"), rate("USD", "2026-02-10", "6")}
	for day, wanted := range map[string]string{"2026-01-01": "5", "2026-01-10": "5", "2026-02-01": "5", "2026-02-10": "6", "2026-03-01": "6"} {
		parsed, _ := clock.ParseDay(day)
		if found := latest(anchor, parsed); found.Rate.String() != wanted {
			t.Error(day, found.Rate)
		}
	}
	if latest(nil, clock.Day{}) != nil {
		t.Error("found a rate where there is none")
	}
}

func TestConversionToAnotherBase(t *testing.T) {
	plan := planConversion([]Rate{rate("BRL", "2026-01-01", "9"), rate("EUR", "2026-01-15", "6"), rate("USD", "2026-01-10", "5")}, "BRL", "USD")
	if !slices.Equal(plan.removed, []string{"BRL2026-01-01", "USD2026-01-10"}) || plan.converted != 1 {
		t.Errorf("%+v", plan)
	}
	if len(plan.created) != 1 || plan.created[0].Currency != "BRL" || plan.created[0].Rate.String() != "0.2" {
		t.Errorf("%+v", plan.created)
	}
	if len(plan.changed) != 1 || plan.changed[0].Rate.String() != "1.2" {
		t.Errorf("%+v", plan.changed)
	}
}

func TestConversionWithoutAnchorDropsTheRate(t *testing.T) {
	plan := planConversion([]Rate{rate("EUR", "2026-01-15", "6")}, "BRL", "USD")
	if len(plan.removed) != 1 || plan.converted != 0 {
		t.Errorf("%+v", plan)
	}
}

func TestChanges(t *testing.T) {
	before, after := rate("USD", "2026-01-10", "5.0"), rate("USD", "2026-01-11", "5")
	changes := changesBetween(&before, &after)
	if len(changes) != 1 || changes[0].Field != "effective_date" || changes[0].Old != "2026-01-10" {
		t.Errorf("%+v", changes)
	}
	if changes := changesBetween(nil, &after); len(changes) != 4 || changes[0].Old != nil {
		t.Errorf("%+v", changes)
	}
}

func TestChosenProvider(t *testing.T) {
	address := " https://rates.test/ "
	chosen, err := chosenProvider(&providerRequest{Provider: " Frankfurter ", URL: &address})
	if err != nil || chosen.address() != "https://rates.test" {
		t.Error(chosen, err)
	}
	if (&providerSettings{Provider: frankfurter}).address() != frankfurterURL || (&providerSettings{Provider: manual}).address() != "" {
		t.Error("wrong address")
	}
	address = "ftp://x"
	if _, err := chosenProvider(&providerRequest{Provider: "other", URL: &address}); err == nil {
		t.Error("accepted")
	}
}
