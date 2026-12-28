package money

import (
	"context"
	"time"

	"aphel/fault"
	"aphel/field"
	"aphel/module"
	"aphel/record"

	"github.com/shopspring/decimal"
)

const (
	Key            = "money"
	Read           = "money.read"
	Amount         = "money.amount"
	BaseField      = "amount_base"
	RateField      = "exchange_rate"
	BaseMetric     = "sum:amount_base"
	RecalculateJob = "money.recalculate"
	RebaseJob      = "money.rebase_completed"
)

var Contract = module.Contract{Name: "money", Version: "1.0.0", Keys: []module.ContractKey{
	{Key: Amount, Kind: module.ExtensionPointKey, Description: "Owner-declared monetary amount and conversion fields"},
	{Key: "money.recalculation", Kind: module.ExtensionPointKey, Description: "Owner-provided conversion recalculation"},
}}

type Mapping struct {
	AmountField   string `json:"amount_field"`
	CurrencyField string `json:"currency_field"`
	BaseField     string `json:"base_amount_field"`
	RateField     string `json:"exchange_rate_field"`
}

func Monetary(mapping Mapping) record.Traits { return record.Traits{Amount: mapping} }

func MappingOf(entity *record.Entity) (Mapping, bool) {
	mapping, found := entity.Traits[Amount].(Mapping)
	return mapping, found
}

type Conversion struct {
	Base     string
	Currency string
	Enabled  bool
	Rate     *decimal.Decimal
}

type Converter interface {
	Conversion(ctx context.Context, currency string) (Conversion, error)
}

type Currencies struct {
	Base     string
	Timezone string
}

type Rates interface {
	Enabled(ctx context.Context, currency string) (bool, error)
	Currencies(ctx context.Context) (*Currencies, error)
	RateOn(ctx context.Context, currency string, day time.Time) (*decimal.Decimal, error)
}

type Recalculation struct {
	Recalculate func(ctx context.Context, currency *string) error
	Rebased     func(ctx context.Context, factor decimal.Decimal) error
}

func Convert(amount, rate decimal.Decimal) decimal.Decimal { return amount.Mul(rate).RoundBank(2) }

func Base(amount, rate *decimal.Decimal) *decimal.Decimal {
	if amount == nil || rate == nil {
		return nil
	}
	converted := Convert(*amount, *rate)
	return &converted
}

func NotEnabled(currency string) error {
	failure := fault.Field("the currency is not enabled for the organization", "currency", currency+" is not one of the enabled currencies")
	failure.Code = "currency_not_enabled"
	return failure
}

func BaseFields() []record.Field {
	return []record.Field{
		{Key: BaseField, Labels: field.Localized("Base currency amount", "Valor na moeda base"), Type: field.Currency},
		{Key: RateField, Labels: field.Localized("Exchange rate", "Taxa de câmbio"), Type: field.Number},
	}
}
