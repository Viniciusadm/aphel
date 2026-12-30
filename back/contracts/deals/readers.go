package deals

import (
	"context"
	"time"

	"aphel/contracts/dashboard"
	"aphel/httpapi"
	"aphel/module"
	"aphel/query"

	"github.com/shopspring/decimal"
)

type ProbabilityGroup struct {
	Month       time.Time
	Probability int
	Count       int
	Amount      decimal.Decimal
}

type ProbabilityRequest struct {
	Source   ProbabilitySource
	Range    *[2]int
	Page     httpapi.Page
	Credited Credited
}

type ProbabilityDeal struct {
	ID            string
	Title         string
	Amount        *decimal.Decimal
	Currency      string
	Probability   int
	StageName     string
	OwnerID       *string
	OwnerName     *string
	ExpectedClose *time.Time
}

type ProbabilityReader interface {
	Groups(ctx context.Context, filter *query.Query, source ProbabilitySource, credited Credited) ([]ProbabilityGroup, error)
	Deals(ctx context.Context, filter *query.Query, request ProbabilityRequest) (found []ProbabilityDeal, total int, err error)
}

func Probabilities(ctx context.Context) (ProbabilityReader, error) {
	return module.Require[ProbabilityReader](ctx, "deal_probability_reader_unavailable", "deal probability reading is not enabled")
}

type RenewalCreation struct {
	Title         string
	Amount        *decimal.Decimal
	Currency      string
	PipelineID    string
	StageID       string
	ExpectedClose *time.Time
	ContactID     *string
	CompanyID     *string
	OwnerID       *string
	Source        *string
	ContractStart *time.Time
	OriginalID    string
}

type RenewalWriter interface {
	CreateRenewal(ctx context.Context, creation RenewalCreation) (string, error)
}

type RenewalCandidate struct {
	ID          string
	ContractEnd time.Time
}

type RenewalsDue struct {
	PipelineID string
	Today      time.Time
	DaysBefore int
	After      *RenewalCandidate
}

type ExistingRenewal struct {
	DealID  string
	Deleted bool
}

type RenewalRow struct {
	ID          string
	Title       string
	Amount      *decimal.Decimal
	Currency    string
	StageName   string
	ContractEnd *time.Time
	OwnerID     *string
	OwnerName   *string
}

type RenewalTarget struct {
	Title   string
	OwnerID *string
}

type RenewalReader interface {
	Target(ctx context.Context, id string) (*RenewalTarget, error)
	Rows(ctx context.Context, filter *query.Query) ([]RenewalRow, error)
	Due(ctx context.Context, due RenewalsDue) ([]RenewalCandidate, error)
	Existing(ctx context.Context, originalID string) (*ExistingRenewal, error)
}

type RevenueTotals struct {
	Count   int
	MRR     *decimal.Decimal
	ARR     *decimal.Decimal
	TCV     *decimal.Decimal
	Partial bool
}

type RevenueSummary interface {
	Summarize(ctx context.Context, view *dashboard.View, conditions []query.Filter, within *query.AggregatePeriod) (RevenueTotals, error)
}

func RevenueMoney(value *decimal.Decimal) *string {
	if value == nil {
		return nil
	}
	written := value.RoundBank(2).StringFixed(2)
	return &written
}
