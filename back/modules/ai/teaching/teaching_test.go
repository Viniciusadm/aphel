package teaching

import (
	"strings"
	"testing"
	"time"

	"aphel/clock"
	"aphel/contracts/ai"
	"aphel/contracts/aiknowledge"
	"aphel/fault"
	"aphel/modules/ai/agents"
)

func at(hour int) clock.Exact {
	return clock.Exact{Time: time.Date(2026, 1, 1, hour, 0, 0, 0, time.UTC)}
}

func texts(rules []rule) string {
	var all []string
	for _, known := range rules {
		all = append(all, known.Text)
	}
	return strings.Join(all, ",")
}

func TestSelectedRules(t *testing.T) {
	rules := []rule{
		{Text: "agent", ScopeKind: aiknowledge.ScopeAgent, ScopeID: "1", CreatedAt: at(0)}, {Text: "all", ScopeKind: aiknowledge.ScopeAll, CreatedAt: at(1)},
		{Text: "service", ScopeKind: aiknowledge.Service, ScopeID: "s", CreatedAt: at(2)}, {Text: "writing", ScopeKind: aiknowledge.ScopeTask, ScopeID: aiknowledge.Writing, CreatedAt: at(3)},
		{Text: "first", ScopeKind: aiknowledge.ScopeAll, CreatedAt: at(0)},
	}
	if found := texts(selected(rules, &ai.Options{Task: agents.AssistTask, Agent: "1"}, []placed{{aiknowledge.Service, "s"}})); found != "first,all,writing,service,agent" {
		t.Error(found)
	}
	if found := texts(selected(rules, &ai.Options{Task: "other"}, nil)); found != "first,all" {
		t.Error(found)
	}
	long := []rule{{Text: strings.Repeat("a", longestBlock), ScopeKind: aiknowledge.ScopeAll}, {Text: "kept", ScopeKind: aiknowledge.ScopeAll, CreatedAt: at(1)}}
	if found := texts(selected(long, &ai.Options{}, nil)); found != "kept" {
		t.Error("the longest rule does not fit", len(found))
	}
}

func TestWrittenRules(t *testing.T) {
	if found := written([]rule{{Text: "a\n b"}}); !strings.HasSuffix(found, ":\n- a b") {
		t.Error(found)
	}
}

func sample() *places {
	return &places{"pt-BR", []place{{aiknowledge.ScopeAgent, "Agente", []aiknowledge.Target{{ID: "1", Label: "Ana"}}}}}
}

func TestCheckedRules(t *testing.T) {
	id := " 1 "
	for _, tested := range []struct {
		input ruleInput
		code  string
	}{
		{ruleInput{Text: "abc", ScopeKind: "all"}, codeInvalid}, {ruleInput{Text: "abcdef", ScopeKind: "all"}, codeConfirm},
		{ruleInput{Text: "abcdef", ScopeKind: "all", Confirmed: true}, ""}, {ruleInput{Text: "abcdef", ScopeKind: "agent"}, codeInvalid},
		{ruleInput{Text: "abcdef", ScopeKind: "agent", ScopeID: &id}, ""},
	} {
		_, err := tested.input.checked(sample())
		if tested.code == "" && err != nil || tested.code != "" && !fault.Is(err, tested.code) {
			t.Errorf("%+v: %v", tested.input, err)
		}
	}
}

func TestReview(t *testing.T) {
	now := at(0).Add(60 * 24 * time.Hour)
	recent := clock.OptionalExact(&now)
	rules := []rule{
		{ID: "1", Text: "Nunca envie boleto vencido", ScopeKind: "all", LastUsedAt: recent}, {ID: "2", Text: "nunca envie boleto vencido!", ScopeKind: "agent", ScopeID: "9", CreatedAt: at(0), UpdatedAt: at(0)},
	}
	found := sample().review(rules, now)
	if len(found.Repeated) != 1 || *found.Repeated[0].OtherID != "1" || len(found.Unused) != 1 || found.Unused[0].ID != "2" || len(found.WithoutPlace) != 1 || found.Full {
		t.Errorf("%+v", found)
	}
}

func TestRelatedRules(t *testing.T) {
	known := &numberedRules{sample(), []rule{{ID: "1", Text: "a", ScopeKind: "all"}}}
	if known.at(int64(0)) != nil || known.at(int64(2)) != nil || known.at("1") != nil || known.at(int64(1)).ID != "1" {
		t.Error("wrong rule")
	}
	if found := known.shown()[0].(map[string]any); found["applies_to"] != "Toda a IA" || found["number"] != 1 {
		t.Error(found)
	}
}
