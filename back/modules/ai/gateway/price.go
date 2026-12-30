package gateway

import (
	"encoding/json"
	"fmt"

	"github.com/shopspring/decimal"
)

type Price string

var (
	million   = decimal.NewFromInt(1_000_000)
	minute    = decimal.NewFromInt(60)
	mostPrice = decimal.NewFromInt(10_000)
)

func (p Price) amount() decimal.Decimal {
	amount, _ := decimal.NewFromString(string(p))
	return amount
}

func (p *Price) Accept(value any) error {
	written := fmt.Sprint(value)
	if _, text := value.(string); !text {
		encoded, err := json.Marshal(value)
		if err != nil {
			return err
		}
		written = string(encoded)
	}
	amount, err := decimal.NewFromString(written)
	if err != nil {
		return fmt.Errorf("invalid value: string %q, expected a Decimal type representing a fixed-point number", written)
	}
	*p = Price(amount.StringFixed(max(-amount.Exponent(), 0)))
	return nil
}

func costOf(count *int64, price *Price, unit decimal.Decimal) *decimal.Decimal {
	if count == nil || price == nil {
		return nil
	}
	cost := decimal.NewFromInt(*count).Mul(price.amount()).DivRound(unit, 28)
	return &cost
}

type Cost string

func costText(amount decimal.Decimal) Cost { return Cost(amount.String()) }

func (c *Cost) Scan(source any) error {
	var amount decimal.Decimal
	if err := amount.Scan(source); err != nil {
		return err
	}
	*c = costText(amount)
	return nil
}
