package conditions

import (
	"testing"
	"time"

	"aphel/field"
	"aphel/query"
	"aphel/record"
)

func sample(t *testing.T) *Context {
	t.Helper()
	zone, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	return &Context{Now: time.Date(2026, 3, 18, 1, 0, 0, 0, time.UTC), Zone: zone, UserID: "U-1", Types: map[string]field.Type{
		"name": field.Text, "amount": field.Number, "phone": field.Phone, "day": field.Date, "at": field.DateTime,
		"flag": field.Checkbox, "tags": field.MultiSelect, "owner": field.User,
	}}
}

func TestLeaves(t *testing.T) {
	context := sample(t)
	for _, tested := range []struct {
		field    string
		operator query.Operator
		value    any
		operand  any
		expected bool
	}{
		{"name", query.Eq, " Ação ", "ACAO", true},
		{"name", query.Neq, nil, "x", true},
		{"name", query.Contains, "Padaria São João", "sao", true},
		{"name", query.Contains, "x", " ", false},
		{"name", query.IsEmpty, "  ", nil, true},
		{"name", query.Gt, "b", "a", false},
		{"amount", query.Eq, int64(5), "5.0", true},
		{"amount", query.Between, 5.5, []any{int64(5), int64(6)}, true},
		{"amount", query.Between, 5.5, []any{int64(5)}, false},
		{"amount", query.In, int64(2), []any{int64(1), int64(2)}, true},
		{"phone", query.Eq, "+55 11 98888-7777", "988887777", true},
		{"phone", query.Eq, "+55 11 98888-7777", "7777", false},
		{"day", query.Today, "2026-03-17", nil, true},
		{"day", query.Today, "2026-03-18", nil, false},
		{"day", query.ThisWeek, "2026-03-16", nil, true},
		{"day", query.WithinLastDays, "2026-03-15", int64(2), true},
		{"day", query.OlderThanDays, "2026-03-15", int64(2), false},
		{"day", query.OlderThanDays, "2026-03-14", int64(2), true},
		{"day", query.OlderThanDays, "2026-03-14", int64(-2), false},
		{"at", query.Eq, "2026-03-18T01:30:00Z", "2026-03-17", true},
		{"at", query.Gt, "2026-03-18T01:30:00Z", "2026-03-18T01:29:59Z", true},
		{"flag", query.Eq, nil, false, true},
		{"flag", query.Neq, true, false, true},
		{"flag", query.Eq, true, "true", false},
		{"tags", query.Eq, []any{"a", "b"}, "B", true},
		{"tags", query.NotIn, []any{"a", "b"}, []any{"b"}, false},
		{"owner", query.Eq, "u-1", "me", true},
	} {
		found := context.Matches(query.Where(tested.field, tested.operator, tested.operand), record.Values{tested.field: tested.value})
		if found != tested.expected {
			t.Errorf("%s %v %s %v = %v", tested.field, tested.value, tested.operator, tested.operand, found)
		}
	}
}

func TestGroups(t *testing.T) {
	context := sample(t)
	values := record.Values{"name": "a"}
	yes, no := *query.Where("name", query.Eq, "a"), *query.Where("name", query.Eq, "b")
	for index, tested := range []struct {
		filter   *query.Filter
		expected bool
	}{
		{query.And(), true}, {query.Or(), true}, {query.And(yes, no), false}, {query.Or(no, yes), true}, {query.Or(no), false},
		{&query.Filter{Related: "people", Inner: &yes}, false},
		{query.Where("missing", query.IsEmpty, nil), false},
	} {
		if found := context.Matches(tested.filter, values); found != tested.expected {
			t.Errorf("group %d = %v", index, found)
		}
	}
}
