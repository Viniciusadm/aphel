package formulas

import (
	"context"

	"aphel/database"
	"aphel/field"
	"aphel/formula"
	"aphel/jobs"
	"aphel/module"
	"aphel/record"
)

const Key = "formulas"

type Projected struct {
	Index int
	Field *field.Definition
}

type Issue struct {
	Index    int
	Property string
	Code     string
	Message  string
}

type Planner interface {
	Issues(ctx context.Context, projected []Projected) ([]Issue, error)
	Recalculation(recordType string) jobs.Job
}

func PlannerOf(ctx context.Context) (Planner, error) {
	return module.Require[Planner](ctx, "formula_planner_unavailable", "formula definition planning is not enabled")
}

type Predicates interface {
	Violations(ctx context.Context, known *field.Definition) ([]string, error)
	Matches(ctx context.Context, known *field.Definition, id string) (bool, error)
}

func PredicatesOf(ctx context.Context) (Predicates, error) {
	return module.Require[Predicates](ctx, "formula_predicates_unavailable", "formula predicates are not enabled")
}

type Condition struct {
	ID         string
	Expression string
	Field      *string
}

type Outcome struct {
	ID      string
	Matched *bool
	Path    string
	Error   *string
}

type Check struct {
	Errors      []string
	FieldExists bool
}

type PreviewRequest struct {
	RecordType string  `json:"record_type"`
	Expression string  `json:"expression"`
	ResultType string  `json:"result_type"`
	Decimals   *uint32 `json:"decimals"`
	RecordID   *string `json:"record_id"`
	FieldKey   *string `json:"field_key"`
}

type AggregateView struct {
	Function string  `json:"function"`
	Relation string  `json:"relation"`
	Field    *string `json:"field"`
}

type Dependencies struct {
	Fields     []string        `json:"fields"`
	Aggregates []AggregateView `json:"aggregates"`
	UsesToday  bool            `json:"uses_today"`
}

type Preview struct {
	Valid        bool             `json:"valid"`
	Errors       []*formula.Error `json:"errors"`
	Kind         *formula.Kind    `json:"kind"`
	Dependencies Dependencies     `json:"dependencies"`
	Evaluated    bool             `json:"evaluated"`
	Value        any              `json:"value"`
}

type Prospective interface {
	Check(ctx context.Context, recordType, expression string, field *string) (*Check, error)
	Evaluate(ctx context.Context, tx *database.Tx, write *record.Write, conditions []Condition) ([]Outcome, error)
	Preview(ctx context.Context, request PreviewRequest) (preview *Preview, matched *bool, err error)
}

func ProspectiveOf(ctx context.Context) (Prospective, error) {
	return module.Require[Prospective](ctx, "prospective_predicates_unavailable", "prospective formula evaluation is not enabled")
}
