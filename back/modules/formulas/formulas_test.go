package formulas

import (
	"testing"
	"time"

	"aphel/field"
	"aphel/fields"
	"aphel/formula"
	"aphel/record"

	"github.com/shopspring/decimal"
)

func withFields(t *testing.T, definitions ...field.Definition) *subject {
	t.Helper()
	found := &subject{entity: &record.Entity{Type: "custom.deal"}}
	for index := range definitions {
		found.fields = append(found.fields, &fields.Resolved{Definition: &definitions[index]})
	}
	return found
}

func number(key string) field.Definition {
	return field.Definition{ID: key, Key: key, Type: field.Number}
}

func computed(key, expression string) field.Definition {
	return field.Definition{ID: key, Key: key, Type: field.Number, Config: field.Config{Expression: expression, Result: field.Number}}
}

func TestStepsFollowTheirDependencies(t *testing.T) {
	plan := planOf(withFields(t, computed("a", "b + c"), computed("b", "c * 2"), computed("c", "x + 1"), number("x")))
	results := plan.compute(&formula.Values{Fields: map[string]any{"x": decimal.NewFromInt(2)}})
	for key, expected := range map[string]int64{"c": 3, "b": 6, "a": 9} {
		if found, ok := results[key].(decimal.Decimal); !ok || !found.Equal(decimal.NewFromInt(expected)) {
			t.Errorf("%s = %v", key, results[key])
		}
	}
}

func TestCyclesLeaveNoResult(t *testing.T) {
	plan := planOf(withFields(t, computed("a", "b + 1"), computed("b", "a + 1"), computed("free", "x")))
	results := plan.compute(&formula.Values{Fields: map[string]any{"x": decimal.NewFromInt(2)}})
	if results["a"] != nil || results["b"] != nil {
		t.Errorf("cyclic formulas resulted in %v and %v", results["a"], results["b"])
	}
	workspace := &workspace{registry: registryOf(t, plan.subject.entity), subjects: map[string]*subject{"custom.deal": plan.subject}}
	cycle, err := workspace.cycle(t.Context(), node{"custom.deal", "a"})
	if err != nil || labels(cycle) != "custom.deal.a → custom.deal.b → custom.deal.a" {
		t.Errorf("cycle %q, %v", labels(cycle), err)
	}
}

func registryOf(t *testing.T, entity *record.Entity) *record.Registry {
	t.Helper()
	registry, err := record.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(entity); err != nil {
		t.Fatal(err)
	}
	return registry
}

func TestResultsAreRoundedAndLimited(t *testing.T) {
	two := 2
	amount := &field.Definition{Type: field.Number, Config: field.Config{Decimals: &two}}
	for written, expected := range map[string]string{"1.005": "1", "1.015": "1.02", "-2.345": "-2.34"} {
		found, _ := resultOf(amount, decimal.RequireFromString(written)).(decimal.Decimal)
		if found.String() != expected {
			t.Errorf("%s became %s", written, found)
		}
	}
	if found := resultOf(amount, decimal.New(1, 18)); found != nil {
		t.Errorf("a number too large was kept: %v", found)
	}
	if found := resultOf(&field.Definition{Type: field.Text}, "  "); found != nil {
		t.Errorf("a blank text was kept: %v", found)
	}
	if found := resultOf(&field.Definition{Type: field.Date}, true); found != nil {
		t.Errorf("a flag was kept as a date: %v", found)
	}
}

func TestProposedMomentsUseTheLocalDay(t *testing.T) {
	zone, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	known := &field.Definition{Type: field.DateTime}
	found, _ := fromProposed(known, "2026-01-11T01:30:00Z", zone).(time.Time)
	if found.Format(field.DayLayout) != "2026-01-10" {
		t.Errorf("found %v", found)
	}
}
