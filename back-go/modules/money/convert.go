package money

import (
	"cmp"
	"context"
	"encoding/json"
	"strings"

	contract "aphel/contracts/money"
	"aphel/fault"
	"aphel/module"

	"github.com/shopspring/decimal"
)

type convertInput struct {
	Currency *string         `json:"currency"`
	Amount   json.RawMessage `json:"amount"`
	From     *string         `json:"from"`
	To       *string         `json:"to"`
}

type rateInfo struct {
	Base     string  `json:"base"`
	Currency string  `json:"currency"`
	Enabled  bool    `json:"enabled"`
	Rate     *string `json:"rate"`

	exact *decimal.Decimal
}

type converted struct {
	Amount string    `json:"amount"`
	From   *rateInfo `json:"from"`
	To     *rateInfo `json:"to"`
	Base   string    `json:"base"`
	Rate   *string   `json:"rate"`
	Answer *string   `json:"converted"`
}

func invalidConversion(field, problem string) error {
	return fault.Field("invalid conversion", field, problem)
}

var convert = module.Handle(module.Operation[convertInput, any]{Key: "currencies.convert"}, module.Spec{
	Description: "Today's exchange rate of a currency to the base currency: { currency } -> { base, currency, enabled, rate }; or convert an amount: { amount, from, to? (default: base currency) } -> { amount, from, to, base, rate, converted } (decimals as strings, rate/converted null when a rate is missing)",
	Effect:      module.Reads,
}, func(ctx context.Context, input convertInput) (any, error) {
	if err := reading(ctx); err != nil {
		return nil, err
	}
	if len(input.Amount) == 0 || string(input.Amount) == "null" {
		return infoOf(ctx, cmp.Or(input.Currency, input.From), "currency")
	}
	return convertAmount(ctx, &input)
})

func infoOf(ctx context.Context, written *string, field string) (*rateInfo, error) {
	if written == nil {
		return nil, invalidConversion(field, "is required")
	}
	code, valid := contract.Code(*written)
	if !valid {
		return nil, invalidConversion(field, "must be a 3-letter ISO currency code")
	}
	source, err := module.Require[contract.Converter](ctx, module.CodeContractUnavailable, "no currency converter is enabled")
	if err != nil {
		return nil, err
	}
	found, err := source.Conversion(ctx, code)
	info := &rateInfo{Base: found.Base, Currency: found.Currency, Enabled: found.Enabled, exact: found.Rate}
	if found.Rate != nil {
		text := contract.Text(*found.Rate)
		info.Rate = &text
	}
	return info, err
}

func convertAmount(ctx context.Context, input *convertInput) (*converted, error) {
	var written string
	if json.Unmarshal(input.Amount, &written) != nil {
		written = string(input.Amount)
	}
	amount, err := decimal.NewFromString(strings.TrimSpace(written))
	if err != nil {
		return nil, invalidConversion("amount", "must be a number")
	}
	from, err := infoOf(ctx, cmp.Or(input.From, input.Currency), "from")
	if err != nil {
		return nil, err
	}
	to, err := infoOf(ctx, cmp.Or(input.To, &from.Base), "to")
	if err != nil {
		return nil, err
	}
	answer := &converted{Amount: contract.Text(amount), From: from, To: to, Base: from.Base}
	if from.exact == nil || to.exact == nil {
		return answer, nil
	}
	if rate, valid := contract.Divide(*from.exact, *to.exact); valid {
		text, value := rate.String(), contract.Text(contract.Convert(amount, rate))
		answer.Rate, answer.Answer = &text, &value
	}
	return answer, nil
}
