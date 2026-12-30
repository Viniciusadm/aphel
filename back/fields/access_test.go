package fields

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"aphel/change"
	"aphel/fault"
	"aphel/field"
	"aphel/record"
)

func restricted() (*record.Entity, *Policy) {
	entity := &record.Entity{Type: "shop.order", Fields: []record.Field{
		{Key: "name", Type: field.Text, Required: true}, {Key: "company_id", Type: field.Text}, {Key: "note", Type: field.Text},
		{Key: "total", Type: field.Number, Computed: "1"}, {Key: "state", Type: field.Text, OwnerManaged: true, Writers: []string{"billing"}},
	}}
	return entity, newPolicy(entity, []rule{
		{"1", "name", true, ReadOnly}, {"2", "company_id", true, Hidden}, {"3", "note", true, ReadOnly}, {"4", "salary", false, Hidden}, {"5", "color", false, Editable},
	})
}

func TestPolicyOfEachField(t *testing.T) {
	entity, policy := restricted()
	resolved := func(id string, system int) *Resolved {
		known := &Resolved{Definition: &field.Definition{ID: id}}
		if system >= 0 {
			known.System, known.Definition.Key = &entity.Fields[system], entity.Fields[system].Key
		}
		return known
	}
	asPlugin := change.With(context.Background(), change.Circumstances{Execution: &change.Execution{ExecutorKind: change.PluginExecutor, Executor: "shop"}})
	for name, known := range map[string]struct {
		ctx   context.Context
		field *Resolved
		want  Access
	}{
		"required system field stays editable": {context.Background(), resolved("1", 0), Editable},
		"hidden":                               {context.Background(), resolved("2", 1), Hidden},
		"read only":                            {context.Background(), resolved("3", 2), ReadOnly},
		"computed":                             {context.Background(), resolved("9", 3), ReadOnly},
		"managed by its owner":                 {context.Background(), resolved("9", 4), ReadOnly},
		"written by its owner":                 {asPlugin, resolved("9", 4), Editable},
		"hidden custom field":                  {context.Background(), resolved("4", -1), Hidden},
		"without rule":                         {context.Background(), resolved("5", -1), Editable},
	} {
		if got := policy.For(known.ctx, known.field); got != known.want {
			t.Errorf("%s: got %s, want %s", name, got, known.want)
		}
	}
}

func TestRedactionRemovesEveryTrace(t *testing.T) {
	_, policy := restricted()
	redaction := policy.Redaction()
	redaction.nested = map[string]*Redaction{"parent": policy.Redaction()}
	item := record.Values{
		"name": "a", "company_id": "x", "company": "Acme", "company_note": "n", CustomPrefix: record.Values{"salary": 1, "color": "red"},
		"parent": record.Values{"company_id": "y", "name": "b"},
	}
	redaction.Apply(item)
	want := record.Values{"name": "a", CustomPrefix: record.Values{"color": "red"}, "parent": record.Values{"name": "b"}}
	if !reflect.DeepEqual(item, want) {
		t.Fatalf("got %v", item)
	}
	for path, hidden := range map[string]bool{"company_id": true, "custom_fields.salary": true, "custom_fields.color": false, "name": false} {
		if redaction.Hides(path) != hidden {
			t.Errorf("%s: expected hidden %v", path, hidden)
		}
	}
}

func TestMaskEvent(t *testing.T) {
	_, policy := restricted()
	for _, known := range []struct{ event, written, want string }{
		{"shop.order.updated", `{"changes":[{"field":"custom_fields.salary","old":1,"new":2},{"field":"name","old":"a","new":"b"}]}`,
			`{"changes":[{"field":"custom_fields.salary","new":"[hidden]","old":"[hidden]"},{"field":"name","new":"b","old":"a"}]}`},
		{"shop.order.created", `{"company_id":"x","total":12345678901234567890}`, `{"company_id":"[hidden]","total":12345678901234567890}`},
		{"shop.order.company_id_changed", `{"from":"x","to":"y","name":"a"}`, `{"from":"[hidden]","name":"a","to":"[hidden]"}`},
		{"shop.order.name_changed", `{"from":"x"}`, `{"from":"x"}`},
		{"shop.order.created", `[1]`, `[1]`},
	} {
		masked, err := policy.MaskEvent(known.event, []byte(known.written))
		if err != nil {
			t.Fatal(err)
		}
		var got, want any
		if json.Unmarshal(masked, &got) != nil || json.Unmarshal([]byte(known.want), &want) != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %s", known.event, masked)
		}
	}
}

func TestCheckWrites(t *testing.T) {
	entity, policy := restricted()
	changed := func(key string) []change.Field { return []change.Field{{Field: key, Old: "a", New: "b"}} }
	for _, known := range []struct {
		err  error
		code string
	}{
		{policy.CheckWrites([]string{"name"}, nil), ""},
		{policy.CheckWrites([]string{"note"}, nil), ""},
		{policy.CheckWrites([]string{"note"}, changed("note")), CodeReadOnly},
		{policy.CheckWrites([]string{"company_id", "note"}, changed("note")), CodeNotAccessible},
		{CheckManaged(context.Background(), entity, []string{"state"}, changed("state")), CodeReadOnly},
		{CheckManaged(context.Background(), entity, nil, changed("state")), ""},
	} {
		if known.code == "" && known.err != nil || known.code != "" && !fault.Is(known.err, known.code) {
			t.Errorf("got %v, want %q", known.err, known.code)
		}
	}
}

func TestAccept(t *testing.T) {
	custom := func(key string, kind field.Type, access Access, active bool) Resolved {
		return Resolved{Definition: &field.Definition{Key: key, Type: kind, Active: active}, Access: access}
	}
	entity, _ := restricted()
	set := &Set{Entity: entity, Fields: []Resolved{
		custom("size", field.Number, Editable, true), custom("color", field.Text, ReadOnly, true), custom("salary", field.Number, Hidden, true),
		custom("old", field.Text, Editable, false), {Definition: &field.Definition{Key: "name", Active: true}, System: &entity.Fields[0]},
	}}
	run := func(mode record.Mode, values, current record.Values) *writer {
		w := &writer{Input: &Input{Entity: entity, Mode: mode, Values: values, Current: current}, set: set}
		for key, value := range values {
			w.accept(key, value)
		}
		return w
	}
	for key, problem := range map[string]string{"nope": "is not a known field", "name": "is a system field", "old": "is inactive", "size": "must be a number"} {
		if w := run(record.Creating, record.Values{key: "x"}, nil); len(w.problems) != 1 || w.problems[0].Message != problem || len(w.writes) != 0 {
			t.Errorf("%s: got %v", key, w.problems)
		}
	}
	if err := run(record.Creating, record.Values{"salary": 1}, nil).refusals.failure(); !fault.Is(err, CodeNotAccessible) {
		t.Errorf("got %v", err)
	}
	if err := run(record.Updating, record.Values{"color": "red"}, record.Values{"color": "blue"}).refusals.failure(); !fault.Is(err, CodeReadOnly) {
		t.Errorf("got %v", err)
	}
	if w := run(record.Updating, record.Values{"color": "blue"}, record.Values{"color": "blue"}); w.refusals.failure() != nil || len(w.writes) != 0 {
		t.Error("an unchanged value is not a write")
	}
}
