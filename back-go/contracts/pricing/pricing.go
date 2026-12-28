package pricing

import (
	"context"
	"time"

	"aphel/module"

	"github.com/shopspring/decimal"
)

const (
	Key = "pricing"
)

var Contract = module.Contract{Name: "pricing", Version: "1.0.0", Keys: []module.ContractKey{
	{Key: "pricing.resolve", Kind: module.ExtensionPointKey, Description: "Scoped price list and tier resolution"},
	{Key: "pricing.bundle", Kind: module.ExtensionPointKey, Description: "Catalog bundle expansion"},
	{Key: "pricing.discounts", Kind: module.ExtensionPointKey, Description: "Scoped role discount limits"},
}}

type Selection struct {
	Currency  string
	CompanyID *string
	On        time.Time
}

type Request struct {
	ListID    string
	ProductID string
	Quantity  decimal.Decimal
	On        time.Time
}

type Resolved struct {
	ListID    string
	ProductID string
	UnitPrice decimal.Decimal
	Currency  string
}

type Summary struct {
	ID       string
	Name     string
	Currency string
}

type Lists interface {
	Find(ctx context.Context, id string) (*Summary, error)
	DefaultFor(ctx context.Context, selection Selection) (*Summary, error)
	Price(ctx context.Context, request Request) (*Resolved, error)
}

type DiscountLimits interface {
	MaxDiscount(ctx context.Context, userID string) (*decimal.Decimal, error)
}

type BundlePricing string

const (
	Fixed BundlePricing = "fixed"
	Sum   BundlePricing = "sum"
)

func (BundlePricing) Choices() []string { return []string{"fixed", "sum"} }

type Component struct {
	ProductID string
	Name      string
	Code      *string
	Quantity  decimal.Decimal
	UnitPrice decimal.Decimal
}

type Expansion struct {
	ProductID  string
	Pricing    BundlePricing
	UnitPrice  decimal.Decimal
	Currency   string
	Components []Component
}

type Bundles interface {
	Expand(ctx context.Context, productID string, listID *string) (*Expansion, error)
}
