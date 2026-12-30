package lines

import (
	"context"
	"time"

	"aphel/change"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/record"

	"github.com/shopspring/decimal"
)

const (
	Key        = "line_items"
	Attachable = "line_items.attachable"

	mostCatalogItems = 1000
)

var Contract = module.Contract{Name: "line-items", Version: "1.0.0", Keys: []module.ContractKey{
	{Key: Attachable, Kind: module.ExtensionPointKey, Description: "Currency and amount fields of line-item hosts"},
	{Key: Changed.Key, Kind: module.ActionHookKey, Description: "Line changes in their owner's transaction"},
}}

var Changed = &module.Hook[TotalsChanged]{Key: "line_items.totals_changed", Kind: module.Action, Description: "Line changes in their owner's transaction"}

type Mapping struct {
	CurrencyField string  `json:"currency_field"`
	AmountField   *string `json:"amount_field"`
	RateField     *string `json:"exchange_rate_field"`
}

func Host(mapping Mapping) record.Traits { return record.Traits{Attachable: mapping} }

func MappingOf(entity *record.Entity) (Mapping, bool) {
	mapping, found := entity.Traits[Attachable].(Mapping)
	return mapping, found
}

type Item struct {
	ID         string
	Record     change.Ref
	Line       Line
	Total      decimal.Decimal
	AmountBase *decimal.Decimal
	Rate       *decimal.Decimal
	Position   int
	CreatedBy  *string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

func Total(items []Item) decimal.Decimal {
	total := decimal.Zero
	for index := range items {
		total = total.Add(items[index].Total)
	}
	return total
}

func (i *Item) MonthlyAmount() (decimal.Decimal, bool) {
	months := i.Line.Recurrence.Months()
	if months == 0 {
		return decimal.Zero, false
	}
	return i.Total.Div(decimal.NewFromInt(months)), true
}

type CatalogItem struct {
	ID         string
	Code       *string
	Name       string
	Unit       *string
	Currency   string
	Price      decimal.Decimal
	Recurrence Recurrence
	TermMonths *int
	Active     bool
}

type Catalog interface {
	RecordType() string
	Items(ctx context.Context, ids []string) ([]CatalogItem, error)
}

type TotalsChanged struct {
	Record change.Ref
	Items  []Item
	Mode   AmountMode
	At     time.Time
}

type Projection struct {
	RecordType string
	Apply      func(ctx context.Context, tx *database.Tx, totals *TotalsChanged) error
}

type Summary struct {
	Currency string
	Items    []Item
	Subtotal decimal.Decimal
	Discount decimal.Decimal
	Total    decimal.Decimal
}

type Lines interface {
	Summary(ctx context.Context, subject change.Ref) (*Summary, error)
	Rows(ctx context.Context, subject change.Ref) ([]Item, error)
	Managed(ctx context.Context, subject change.Ref) (bool, error)
	SyncRate(ctx context.Context, tx *database.Tx, subject change.Ref, rate *decimal.Decimal) error
	Rebase(ctx context.Context, tx *database.Tx, subject change.Ref, factor decimal.Decimal) error
	Replace(ctx context.Context, subject change.Ref, items []Line) (bool, error)
}

func CatalogItems(ctx context.Context, ids []string) (map[string]CatalogItem, error) {
	if len(ids) > mostCatalogItems {
		return nil, fault.New(fault.Validation, "", "at most 1000 catalog items may be requested")
	}
	found := make(map[string]CatalogItem, len(ids))
	if len(ids) == 0 {
		return found, nil
	}
	catalogs, err := module.Extensions[Catalog](ctx)
	if err != nil {
		return nil, err
	}
	for _, source := range catalogs {
		items, err := source.Items(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			if _, repeated := found[item.ID]; repeated {
				return nil, fault.New(fault.Internal, "", "catalog item identity is ambiguous")
			}
			found[item.ID] = item
		}
	}
	return found, nil
}
