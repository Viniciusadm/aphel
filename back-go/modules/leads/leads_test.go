package leads

import (
	"reflect"
	"testing"
	"time"

	"aphel/clock"
	contract "aphel/contracts/leads"
	"aphel/fault"
	"aphel/field"
	"aphel/payload"
)

var known = stageOptions{
	{Value: leadStage, Label: "Lead", Active: true}, {Value: qualifiedStage, Label: "Qualified", Position: 1, Active: true},
	{Value: customerStage, Label: "Customer", Position: 2, Active: true}, {Value: "retired", Label: "Retired", Position: 3},
}

func TestRulesApplyOnlyFromTheirStages(t *testing.T) {
	settings := settingsFrom(nil)
	for _, sample := range []struct {
		trigger Trigger
		current *string
		applies bool
	}{
		{dealCreated, nil, true}, {dealCreated, new(leadStage), true}, {dealCreated, new(opportunityStage), false}, {dealCreated, new(customerStage), false},
		{dealWon, new(opportunityStage), true}, {dealWon, new(customerStage), false}, {allDealsLost, nil, false}, {allDealsLost, new(opportunityStage), true},
	} {
		if applies := settings.rule(sample.trigger).appliesFrom(sample.current); applies != sample.applies {
			t.Errorf("%s from %v: %v", sample.trigger, sample.current, applies)
		}
	}
}

func TestStoredRulesCompleteWithTheUsualOnes(t *testing.T) {
	settings := settingsFrom([]storedRule{{Trigger: allDealsLost, Enabled: new(false)}, {Trigger: "unknown"}})
	if rule := settings.rule(allDealsLost); rule.Enabled || rule.Target != qualifiedStage || len(settings.Rules) != 3 {
		t.Errorf("got %+v", settings.Rules)
	}
}

func TestSettingsRequest(t *testing.T) {
	current := settingsFrom(nil)
	next, err := (&settingsRequest{
		Rules:        []ruleInput{{Trigger: " deal_won ", Target: new(" qualified "), From: &[]string{"lead", " lead ", "retired"}}},
		Disqualified: payload.Optional[string]{Set: true, Value: new(" lead ")},
	}).over(current, known)
	if err != nil {
		t.Fatal(err)
	}
	if rule := next.rule(dealWon); rule.Target != qualifiedStage || !reflect.DeepEqual(rule.From, []string{"lead", "retired"}) || *next.Disqualified != leadStage {
		t.Errorf("got %+v", next)
	}
	if current.rule(dealWon).Target != customerStage {
		t.Error("the current settings were changed")
	}
	_, err = (&settingsRequest{
		Rules:        []ruleInput{{Trigger: "x"}, {Trigger: "deal_won", Target: new("retired"), From: &[]string{"zz"}}, {Trigger: "deal_won"}},
		Disqualified: payload.Optional[string]{Set: true, Value: new("zz")},
	}).over(current, known)
	var paths []string
	for _, violation := range fault.From(err).Fields {
		paths = append(paths, violation.Field)
	}
	if !reflect.DeepEqual(paths, []string{"rules.0.trigger", "rules.1.target_stage", "rules.1.from_stages", "rules.2.trigger", "disqualified_stage"}) {
		t.Errorf("got %v", paths)
	}
}

func at(written int) clock.Moment {
	return clock.Moment{Time: time.Date(2026, 3, written, 12, 0, 0, 0, time.UTC)}
}

func TestStageReports(t *testing.T) {
	period := &window{from: at(5).Truncate(day), to: at(20).Truncate(day)}
	spans := []span{
		{"b", leadStage, at(6), nil},
		{"a", qualifiedStage, at(8), new(at(12))}, {"a", leadStage, at(6), new(at(8))}, {"a", "gone", at(12), nil},
		{"c", leadStage, at(1), new(at(9))}, {"c", customerStage, at(9), nil},
	}
	current := []stageCount{{leadStage, 4}, {"retired", 1}}
	stages := orderedStages(known, spans, current)
	reports := stageReports(stages, period, spans, current)
	if len(reports) != 5 || reports[3].Stage != "gone" || reports[4].Label != "Retired" || reports[4].Active {
		t.Fatalf("got %+v", reports)
	}
	lead := reports[0]
	if lead.Entered != 2 || lead.Converted != 1 || lead.Current != 4 || *lead.ConversionRate != 0.5 || lead.Completed != 1 || *lead.AverageDays != 2 || *lead.Next != qualifiedStage {
		t.Errorf("got %+v", lead)
	}
	if last := reports[4]; last.Next != nil || last.ConversionRate != nil || last.AverageDays != nil {
		t.Errorf("got %+v", last)
	}
}

func TestReportPeriod(t *testing.T) {
	now := time.Date(2026, 3, 31, 15, 0, 0, 0, time.UTC)
	kind, period, err := (&reportParameters{}).read(now)
	if err != nil || kind != "people.person" || period.from.Format(time.DateOnly) != "2026-01-01" || !period.end().Equal(time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("got %s %+v %v", kind, period, err)
	}
	for _, parameters := range []reportParameters{{Kind: new("deals.deal")}, {From: new("x")}, {From: new("2026-04-01")}, {From: new("2024-03-30")}} {
		if _, _, err := parameters.read(now); err == nil {
			t.Errorf("%+v was accepted", parameters)
		}
	}
}

func TestFreeKeys(t *testing.T) {
	existing := []Reason{{Key: "no_budget", Position: 4}, {Key: "no_budget_2"}}
	if key, err := freeKey(existing, nil, "No budget"); err != nil || key != "no_budget_3" {
		t.Errorf("got %s %v", key, err)
	}
	if _, err := freeKey(existing, new("no_budget"), ""); !fault.Is(err, "disqualification_reason_key_taken") {
		t.Errorf("got %v", err)
	}
	if position := nextPosition(existing); position != 5 {
		t.Errorf("got %d", position)
	}
}

func TestConversionValues(t *testing.T) {
	lead := &contract.Lead{ID: "p", Values: map[string]any{"name": "Ana", "company_id": "c", "source": "site"}}
	values := dealValues(lead, &contract.ConvertRequest{PipelineID: "f", Title: new(" "), Amount: new("10")})
	if !reflect.DeepEqual(values, map[string]any{"title": "Ana", "pipeline_id": "f", "contact_id": "p", "amount": "10", "company_id": "c", "source": "site"}) {
		t.Errorf("got %v", values)
	}
	conversion := &contract.Conversion{Lead: lead, Deal: values}
	if err := enrich(conversion, []map[string]any{{"deal": map[string]any{"title": "B"}}, {"company": map[string]any{"name": "X"}}}); err != nil {
		t.Fatal(err)
	}
	if conversion.Deal["title"] != "B" || conversion.Company["name"] != "X" {
		t.Errorf("got %+v", conversion)
	}
}

func TestStagesOfTheField(t *testing.T) {
	if len(stages.Options) != 5 || stages.Type != field.Select {
		t.Errorf("got %+v", stages)
	}
}
