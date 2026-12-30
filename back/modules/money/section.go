package money

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"aphel/access"
	"aphel/contracts/configuration"
	contract "aphel/contracts/money"
	"aphel/database"
	"aphel/portable"
)

const sectionKey = "currencies"

var section = &portable.Section[[]string]{Name: sectionKey, Place: 50, Read: exported, Check: checkSection, Steps: steps}

func knownCodes(ctx context.Context) (base string, codes []string, err error) {
	known, err := currenciesOf(ctx)
	if err != nil {
		return "", nil, err
	}
	enabled, err := enabledCurrencies(ctx, known.Base)
	for _, currency := range enabled {
		codes = append(codes, currency.code)
	}
	return known.Base, codes, err
}

func exported(ctx context.Context) (any, error) {
	_, codes, err := knownCodes(ctx)
	if err != nil || len(codes) == 0 {
		return nil, err
	}
	return codes, nil
}

func checkSection(_ context.Context, _ *configuration.Package, content []string, issues *portable.Issues) error {
	if len(content) > mostCurrencies {
		issues.Add("", "too_many_currencies", fmt.Sprintf("a package can enable at most %d currencies", mostCurrencies))
	}
	seen := map[string]bool{}
	for index, written := range content {
		code, valid := contract.Code(written)
		switch {
		case !valid:
			issues.Add(strconv.Itoa(index), "invalid_currency", codeProblem)
		case seen[code]:
			issues.Add(strconv.Itoa(index), "duplicated_currency", "is declared more than once")
		}
		seen[code] = true
	}
	return nil
}

func steps(ctx context.Context, _ *configuration.Package, content []string, at time.Time) ([]portable.Step, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	base, enabled, err := knownCodes(ctx)
	if err != nil {
		return nil, err
	}
	var planned []portable.Step
	seen := map[string]bool{base: true}
	for _, written := range content {
		code, valid := contract.Code(written)
		if !valid || seen[code] {
			continue
		}
		seen[code] = true
		item := configuration.NewItem(sectionKey, "currency", code, code)
		if slices.Contains(enabled, code) {
			item = item.Compared(nil)
		} else {
			item = item.Created([]configuration.Change{{Property: "enabled", Proposed: true}})
		}
		planned = append(planned, portable.Step{Item: item, Write: func(ctx context.Context, tx *database.Tx, _ *configuration.Run) error {
			return enable(ctx, tx, code, &scope.UserID, at)
		}})
	}
	return planned, nil
}
