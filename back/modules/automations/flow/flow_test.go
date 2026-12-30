package flow

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
	"time"

	"aphel/contracts/automation"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/query"
	"aphel/record"
)

func parsed(t *testing.T, written string) *Definition {
	t.Helper()
	var content any
	if err := json.Unmarshal([]byte(written), &content); err != nil {
		t.Fatal(err)
	}
	definition, err := Parse(content)
	if err != nil {
		t.Fatal(err)
	}
	return definition
}

func contract() *fields.Set {
	return fields.SetOf(&record.Entity{Type: "custom.contract"}, []field.Definition{
		{Key: "due", Type: field.Date, Active: true}, {Key: "meet", Type: field.DateTime, Active: true}, {Key: "size", Type: field.Number, Active: true},
	})
}

func messages(problems fault.Problems) (found []string) {
	for _, problem := range problems {
		found = append(found, problem.Field+" "+problem.Message)
	}
	return found
}

func TestDefinitionsKeepTheirShape(t *testing.T) {
	written := `{"start":"a","steps":[{"id":"a","type":"action","action":"add_tag","config":{"tag_id":"x"},"next":"b"},{"id":"b","type":"wait","duration":"2d"}]}`
	definition := parsed(t, written)
	again, err := json.Marshal(definition)
	if err != nil {
		t.Fatal(err)
	}
	var before, after any
	json.Unmarshal([]byte(written), &before)
	json.Unmarshal(again, &after)
	if !reflect.DeepEqual(before, after) {
		t.Errorf("%s", again)
	}
	if !definition.Acts() || !definition.Behaviour().OnPause || definition.Behaviour().OnPublish {
		t.Error(definition.Behaviour())
	}
}

func TestStructure(t *testing.T) {
	if problems := parsed(t, `{"start":"a","steps":[{"id":"a","type":"wait","duration":"1d"}]}`).StructureProblems(); len(problems) > 0 {
		t.Error(messages(problems))
	}
	for name, written := range map[string]string{
		"cycle":  `{"start":"a","steps":[{"id":"a","type":"wait","duration":"1d","next":"b"},{"id":"b","type":"wait","duration":"1d","next":"a"}]}`,
		"orphan": `{"start":"a","steps":[{"id":"a","type":"wait","duration":"1d"},{"id":"b","type":"wait","duration":"1d"}]}`,
		"twice":  `{"start":"a","steps":[{"id":"a","type":"wait","duration":"1d"},{"id":"a","type":"wait","duration":"1d"}]}`,
		"start":  `{"start":"z","steps":[{"id":"a","type":"wait","duration":"1d"}]}`,
		"next":   `{"start":"a","steps":[{"id":"a","type":"wait","duration":"1d","next":"z"}]}`,
	} {
		if len(parsed(t, written).StructureProblems()) == 0 {
			t.Error(name)
		}
	}
}

func TestTemplates(t *testing.T) {
	now := time.Date(2026, 3, 10, 15, 0, 0, 0, time.UTC)
	scope := &Scope{
		Record: map[string]any{"title": "Alfa", "custom_fields": map[string]any{"pin": "123", "size": 3.0}}, Trigger: map[string]any{"type": "manual"},
		Now: now, Zone: time.UTC, Sensitive: map[string]bool{"pin": true},
	}
	rendered, err := scope.Render(map[string]any{"a": "Oi {{record.title}}", "b": "{{record.custom.size}}", "c": "x{{record.custom.pin}}", "d": "{{today + 1w}}", "e": "{{record.none}}"})
	if err != nil {
		t.Fatal(err)
	}
	value, masked := rendered.Value.(map[string]any), rendered.Masked.(map[string]any)
	if value["a"] != "Oi Alfa" || value["b"] != 3.0 || value["c"] != "x123" || value["d"] != "2026-03-17" || value["e"] != nil {
		t.Errorf("%v", value)
	}
	if !rendered.Sensitive || masked["c"] == "x123" || masked["a"] != "Oi Alfa" {
		t.Errorf("%v", masked)
	}
}

func TestConditionsOverTheEvent(t *testing.T) {
	evaluation := Evaluation{Trigger: map[string]any{"changed_fields": []any{"amount"}, "previous": map[string]any{"size": 5.0}}, Now: time.Now(), Zone: time.UTC, Fields: contract()}
	event := query.Where("trigger.previous.size", query.Lt, 10.0)
	if rest, result := evaluation.Remaining(event); rest != nil || !result {
		t.Error(rest, result)
	}
	both := query.And(*event, *query.Where("name", query.Eq, "x"))
	if rest, _ := evaluation.Remaining(both); rest == nil || UsesTrigger(rest) || !UsesTrigger(both) || UsesTrigger(RecordPart(both)) {
		t.Error(rest)
	}
	no := query.And(*query.Where("trigger.previous.size", query.Gt, 10.0), *query.Where("name", query.Eq, "x"))
	if rest, result := evaluation.Remaining(no); rest != nil || result {
		t.Error(rest, result)
	}
}

func TestPlans(t *testing.T) {
	spec := func(kind string, options map[string]any) *automation.TriggerSpec {
		return &automation.TriggerSpec{Type: kind, Options: options}
	}
	for _, wrong := range []*automation.TriggerSpec{
		spec(DateRelative, map[string]any{"field": "size"}), spec(DateRelative, map[string]any{"field": "due", "offset": "x"}),
		spec(DateRelative, map[string]any{"field": "meet", "at": "10:00"}), spec(RecordStale, map[string]any{"mode": SameStage, "days": int64(3)}),
		spec(RecordStale, map[string]any{"mode": "no_update", "days": int64(0)}), spec(Scheduled, map[string]any{"cron": "0 */5 * * * *"}),
	} {
		if len(PlanProblems(wrong, contract())) == 0 {
			t.Error(wrong)
		}
	}
	right := spec(DateRelative, map[string]any{"field": "due", "offset": "-3d", "at": "09:00"})
	if problems := PlanProblems(right, contract()); len(problems) > 0 {
		t.Error(messages(problems))
	}
	plan, _, _ := ParsePlan(right)
	zone := time.FixedZone("BRT", -3*3600)
	due := ValueDue(plan.Due, map[string]any{"custom_fields": map[string]any{"due": "2026-03-10"}}, contract(), zone)
	if due == nil || !due.At.Equal(time.Date(2026, 3, 7, 12, 0, 0, 0, time.UTC)) {
		t.Errorf("%+v", due)
	}
	daily, _, _ := ParsePlan(spec(Scheduled, map[string]any{"cron": "0 0 9 * * *"}))
	after := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	latest := LatestOccurrence(daily.Schedule, after, after.AddDate(0, 0, 5), zone)
	if latest == nil || !latest.Equal(time.Date(2026, 3, 5, 12, 0, 0, 0, time.UTC)) {
		t.Error(latest)
	}
}

func TestWaits(t *testing.T) {
	definition := parsed(t, `{"start":"a","steps":[{"id":"a","type":"wait","until_field":"due","offset":"-1d","next":"b"},{"id":"b","type":"wait","until_field":"size"},{"id":"c","type":"wait"}]}`)
	at, err := definition.Steps[0].ResumeAt(map[string]any{"custom_fields": map[string]any{"due": "2026-03-10"}}, contract(), time.UTC, time.Now())
	if err != nil || at == nil || !at.Equal(time.Date(2026, 3, 9, 0, 0, 0, 0, time.UTC)) {
		t.Error(at, err)
	}
	if at, err := definition.Steps[0].ResumeAt(map[string]any{}, contract(), time.UTC, time.Now()); at != nil || err != nil {
		t.Error(at, err)
	}
	var problems fault.Problems
	definition.WaitProblems(contract(), &problems)
	if found := messages(problems); len(found) != 2 || !slices.IsSorted(found) {
		t.Error(found)
	}
}
