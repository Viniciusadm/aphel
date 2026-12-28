package formulas

import (
	"context"
	"math"
	"strings"
	"unicode/utf8"

	"aphel/access"
	"aphel/clock"
	contract "aphel/contracts/formulas"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/formula"
	"aphel/module"
	"aphel/query"
	"aphel/record"
)

const (
	previewKey     = "formula_preview"
	invalidPreview = "invalid formula preview"
	mostDecimals   = 6
	longestKey     = 64
)

type fieldView struct {
	Key      string       `json:"key"`
	Label    string       `json:"label"`
	Kind     formula.Kind `json:"kind"`
	Formula  bool         `json:"is_formula"`
	Currency bool         `json:"is_currency"`
}

type relatedView struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

type relationView struct {
	Key    string        `json:"key"`
	Label  string        `json:"label"`
	Target *string       `json:"target"`
	Fields []relatedView `json:"fields"`
}

type catalog struct {
	RecordType string             `json:"record_type"`
	Fields     []fieldView        `json:"fields"`
	Relations  []relationView     `json:"relations"`
	Functions  []formula.Function `json:"functions"`
}

func describe(ctx context.Context, kind string) (*catalog, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	workspace, err := newWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	entity, err := workspace.registry.Require(kind)
	if err != nil {
		return nil, err
	}
	found, err := workspace.subject(ctx, entity)
	if err != nil {
		return nil, err
	}
	answer := &catalog{entity.Type, []fieldView{}, []relationView{}, formula.Functions}
	for _, known := range found.fields {
		if kind := kindOf(known.Type); kind != formula.Null {
			answer.Fields = append(answer.Fields, fieldView{known.Key, known.Label, kind, known.IsFormula(), known.Type == field.Currency})
		}
	}
	for _, known := range found.relations {
		view := relationView{Key: known.key, Label: known.label, Fields: []relatedView{}}
		if known.target != nil {
			view.Target = &known.target.Type
		}
		for _, related := range known.fields {
			view.Fields = append(view.Fields, relatedView{related.key, related.label})
		}
		answer.Relations = append(answer.Relations, view)
	}
	return answer, nil
}

func resultNamed(written string) (field.Type, bool) {
	switch written {
	case "boolean":
		return field.Checkbox, true
	case "number", "currency", "date", "text":
		return field.Type(written), true
	}
	return "", false
}

func trimmed(written *string) string {
	if written == nil {
		return ""
	}
	return strings.TrimSpace(*written)
}

func draftOf(set *fields.Set, request *contract.PreviewRequest, result field.Type) *field.Definition {
	key := trimmed(request.FieldKey)
	existing := set.Find(key)
	var decimals *int
	if request.Decimals != nil {
		allowed := int(min(*request.Decimals, mostDecimals))
		decimals = &allowed
	}
	if existing != nil && existing.IsFormula() {
		draft := *existing.Definition
		draft.Type, draft.Config.Result, draft.Config.Expression = result, result, request.Expression
		if decimals != nil {
			draft.Config.Decimals = decimals
		}
		return &draft
	}
	if existing != nil || !field.Identifier(key, longestKey) {
		key = previewKey
	}
	return &field.Definition{
		RecordType: set.Entity.Type, Key: key, Label: previewKey, Type: result, Active: true, Position: math.MaxInt32,
		Config: field.Config{Decimals: decimals, Expression: request.Expression, Result: result},
	}
}

func view(compiled *formula.Compiled, errors []*formula.Error) *contract.Preview {
	answer := &contract.Preview{Errors: append([]*formula.Error{}, errors...), Dependencies: contract.Dependencies{Fields: []string{}, Aggregates: []contract.AggregateView{}}}
	if compiled == nil {
		return answer
	}
	if compiled.Kind != formula.Null {
		answer.Kind = &compiled.Kind
	}
	answer.Dependencies.Fields = compiled.SortedFields()
	answer.Dependencies.UsesToday = compiled.UsesToday
	for _, aggregate := range compiled.SortedAggregates() {
		shown := contract.AggregateView{Function: aggregate.Function, Relation: aggregate.Relation}
		if aggregate.Field != "" {
			shown.Field = &aggregate.Field
		}
		answer.Dependencies.Aggregates = append(answer.Dependencies.Aggregates, shown)
	}
	return answer
}

func preview(ctx context.Context, request contract.PreviewRequest) (*contract.Preview, error) {
	answer, err := previewed(ctx, &request)
	if err != nil {
		return nil, err
	}
	answer.Valid = len(answer.Errors) == 0
	return answer, nil
}

func previewed(ctx context.Context, request *contract.PreviewRequest) (*contract.Preview, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	entity, err := registry.Require(strings.TrimSpace(request.RecordType))
	if err != nil {
		return nil, err
	}
	result, known := resultNamed(strings.TrimSpace(request.ResultType))
	if !known {
		return nil, fault.Field(invalidPreview, "result_type", "must be one of number, currency, date, text, boolean")
	}
	id := trimmed(request.RecordID)
	if id != "" {
		if id, known = clock.ParseID(id); !known {
			return nil, fault.Field(invalidPreview, "record_id", "must be a valid id")
		}
	}
	workspace, err := newWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	set, err := workspace.set(ctx, entity)
	if err != nil {
		return nil, err
	}
	draft := draftOf(set, request, result)
	workspace = workspace.replacing(draft)
	subject, err := workspace.subject(ctx, entity)
	if err != nil {
		return nil, err
	}
	compiled, errors := formula.Compile(request.Expression, subject)
	answer := view(compiled, errors)
	if compiled == nil {
		return answer, nil
	}
	if err := workspace.object(ctx, entity, draft, compiled, answer); err != nil || id == "" || len(answer.Errors) > 0 {
		return answer, err
	}
	return answer, applied(ctx, planOf(subject), draft, id, answer)
}

func (w *workspace) object(ctx context.Context, entity *record.Entity, draft *field.Definition, compiled *formula.Compiled, answer *contract.Preview) error {
	object := func(code, message string) {
		answer.Errors = append(answer.Errors, &formula.Error{Code: code, Message: message, End: utf8.RuneCountInString(draft.Config.Expression)})
	}
	if !fits(compiled.Kind, draft.Config.Result) {
		object(formula.CodeIncompatible, unfit(compiled.Kind, draft.Config.Result))
	}
	visible, err := fields.Visible(ctx, entity)
	if err != nil {
		return err
	}
	for _, key := range compiled.SortedFields() {
		if visible.Hides(key) {
			object(formula.CodeNotAccessible, "field "+key+" is not accessible")
		}
	}
	cycle, err := w.cycle(ctx, node{entity.Type, draft.Key})
	if cycle != nil {
		object(formula.CodeCycle, labels(cycle))
	}
	return err
}

func applied(ctx context.Context, plan *plan, draft *field.Definition, id string, answer *contract.Preview) error {
	missing := fault.New(fault.NotFound, "record_not_found", "record was not found")
	allowed, err := query.Allows(ctx, plan.entity, plan.entity.Read, id)
	if err != nil {
		return err
	}
	if !allowed {
		return missing
	}
	found, err := plan.evaluate(ctx, []string{id})
	if err != nil {
		return err
	}
	record, exists := found[id]
	if !exists {
		return missing
	}
	answer.Evaluated = true
	if value := storable(record.results[draft.ID]); value != nil {
		answer.Value = draft.JSON(value)
	}
	return nil
}
