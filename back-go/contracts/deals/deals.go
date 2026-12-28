package deals

import (
	"context"
	"time"

	"aphel/change"
	"aphel/contracts/crm"
	lines "aphel/contracts/line_items"
	"aphel/database"
	"aphel/module"

	"github.com/shopspring/decimal"
)

const (
	Key        = "deals"
	RecordType = "deals.deal"

	Created  = "deal.created"
	Reopened = "deal.reopened"
	Won      = "deal.won"
	Lost     = "deal.lost"
	Deleted  = "deal.deleted"

	LongestTitle = 255
)

var Contract = module.Contract{Name: "deals", Version: "1.0.0", Keys: []module.ContractKey{
	{Key: RecordType, Kind: module.ReferenceKey, Description: "A deal record"},
	{Key: "deals.probability_reader", Kind: module.ExtensionPointKey, Description: "Scoped probability groups and deal snapshots"},
	{Key: "deals.credit_reader", Kind: module.ExtensionPointKey, Description: "Scoped split-credit totals and monthly buckets"},
}}

type Revenue struct {
	AmountBase    *decimal.Decimal
	ExchangeRate  *decimal.Decimal
	MRR           *decimal.Decimal
	ARR           *decimal.Decimal
	TCV           *decimal.Decimal
	ContractStart *time.Time
	ContractEnd   *time.Time
	RenewalOf     *string
}

type RevenueState struct {
	Revenue
	WonOn *time.Time
}

type LockedAmount struct {
	Amount   *decimal.Decimal
	Currency string
}

type Financials interface {
	LockAmount(ctx context.Context, tx *database.Tx, id string) (*LockedAmount, error)
	SetAmount(ctx context.Context, tx *database.Tx, id string, amount decimal.Decimal, at time.Time) error
	LockRevenue(ctx context.Context, tx *database.Tx, id string) (*RevenueState, error)
	SaveRevenue(ctx context.Context, tx *database.Tx, id string, revenue *Revenue, at time.Time) error
	OpenIDs(ctx context.Context, tx *database.Tx, currency string) ([]string, error)
}

type RevenueCalculator func(revenue *Revenue, items []lines.Item, wonOn *time.Time)

type Parties struct {
	ContactID *string
	CompanyID *string
}

type Outcomes struct {
	Open, Won, Lost int
}

type Lifecycle interface {
	People(ctx context.Context, id string) ([]string, error)
	Parties(ctx context.Context, id string) (*Parties, error)
	Outcomes(ctx context.Context, recordType, id string) (Outcomes, error)
}

type ProbabilitySource int

const (
	OfStage ProbabilitySource = iota
	OfDealOrStage
)

type Credited struct {
	UserID string
	TeamID string
}

func (c Credited) Any() bool { return c != Credited{} }

type CreditTotals struct {
	Count  int
	Amount decimal.Decimal
}

type CreditReader interface {
	WonTotal(ctx context.Context, credited Credited, amount string, from, to time.Time) (CreditTotals, error)
	WonMonths(ctx context.Context, credited Credited, amount string, from, to time.Time) (map[string]CreditTotals, error)
}

var Resource = change.PublicResource{Key: RecordType, Schema: "DealResponse", Nested: map[string]string{"company": crm.Company, "contact": crm.Contact}}
