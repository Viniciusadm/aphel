package agents

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	contract "aphel/contracts/agents"
	"aphel/contracts/ai"
	"aphel/contracts/configuration"
	"aphel/fault"
	"aphel/module"
	"aphel/payload"
	"aphel/record"
)

func input(t *testing.T, written string) *agentInput {
	t.Helper()
	var read agentInput
	if err := payload.Decode([]byte(written), &read); err != nil {
		t.Fatal(err)
	}
	return &read
}

func TestAgentDefaults(t *testing.T) {
	built := input(t, `{"name":" Ana ","record_type":"x","tier":"strong","enabled":true,"tools":["b","a","b"],"instructions":" "}`).build("1", 1)
	if built.Name != "Ana" || !built.RequiresApproval || built.ApprovalScope != approveWrites || built.MaxSteps != usualSteps || built.Instructions != nil {
		t.Errorf("%+v", built)
	}
	if !slices.Equal(built.Tools, []string{"a", "b"}) {
		t.Error(built.Tools)
	}
}

func TestAgentChecks(t *testing.T) {
	registry, err := record.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	wrong := input(t, `{"name":"","record_type":"x","tier":"embedding","enabled":true,"tools":["none"],"max_steps":21,"approval_scope":"all","conditions":{"a":1}}`)
	var fields []string
	for _, problem := range wrong.check(registry, nil) {
		fields = append(fields, problem.Field)
	}
	if expected := []string{"name", "record_type", "tier", "tools", "conditions", "approval_scope", "max_steps"}; !slices.Equal(fields, expected) {
		t.Error(fields)
	}
}

func TestActionsHeldForApproval(t *testing.T) {
	for _, sample := range []struct {
		requires bool
		scope    string
		effect   module.Effect
		held     bool
	}{
		{true, approveWrites, module.Writes, true}, {true, approveWrites, module.Reads, false}, {true, approveExternal, module.Writes, false},
		{true, approveExternal, module.External, true}, {false, approveWrites, module.External, false},
	} {
		if agent := (&Agent{RequiresApproval: sample.requires, ApprovalScope: sample.scope}); agent.holds(&module.Spec{Effect: sample.effect}) != sample.held {
			t.Errorf("%+v", sample)
		}
	}
}

func TestTeamFeedback(t *testing.T) {
	refused := finding{"tool": "a.b", "refused": "x", teamFeedback: "wrong \"name\""}
	if told := feedback([]finding{refused}); !strings.HasSuffix(told, `- about a.b: "wrong \"name\""`) {
		t.Error(told)
	}
	if told := feedback([]finding{refused, {"tool": "a.b", "result": "{}"}}); told != "" {
		t.Error("the action was done later", told)
	}
}

func TestAwaitedDocuments(t *testing.T) {
	id := "0199d6f0-0000-7000-8000-000000000001"
	found := awaitedIn([]finding{
		{"result": `{"awaits":{"document":{"record_type":"a","record_id":"` + id + `","document_type":"b"}},"other":1}`},
		{"result": `{"awaits":{"document":{"record_type":"a","record_id":"no","document_type":"b"}}}`}, {"result": "cut…"}, {"event": "x"},
	})
	if len(found) != 1 || found[0] != (awaitedDocument{"a", id, "b"}) {
		t.Error(found)
	}
}

func TestReadableInput(t *testing.T) {
	shown := readableInput(json.RawMessage(`{"record_id":"1","id":"2","record_type":"t","body":"Olá\ntudo","subject":" Oi ","amount":3,"empty":" ","due_date":null}`), "pt-BR")
	if shown != "amount: 3\n\nOlá\ntudo\n\nAssunto: Oi" {
		t.Error(shown)
	}
	if shown := readableInput(json.RawMessage(`" x "`), "en"); shown != "x" {
		t.Error(shown)
	}
}

func TestTranscript(t *testing.T) {
	messages := messagesOf([]contract.Line{{Body: "hello"}, {Inbound: true, Body: "a"}, {Inbound: true, Body: " "}, {Inbound: true, Body: "b"}, {Body: "c"}})
	if len(messages) != 2 || messages[0].Role != ai.User || messages[0].Text() != "a\nb" {
		t.Errorf("%+v", messages)
	}
	if last := addingToLast(messages, "d"); len(last) != 3 || last[2].Role != ai.User {
		t.Errorf("%+v", last)
	}
	if empty := messagesOf(nil); len(empty) != 1 {
		t.Errorf("%+v", empty)
	}
}

func TestFailuresTold(t *testing.T) {
	failure := fault.Fields("invalid", fault.Violation{Field: "a", Message: "is required"})
	if told := ai.AnswerText(nil, failure); !strings.HasSuffix(told, "invalid (a: is required)") || !strings.HasPrefix(told, "The tool failed: ") {
		t.Error(told)
	}
}

func TestPrunedTools(t *testing.T) {
	tools := ai.Toolbox{{Key: "a.b"}}
	content := []any{map[string]any{"key": "k", "tools": []any{"a.b", "gone"}}, map[string]any{"key": "other"}}
	kept, removed := pruneTools(content, tools)
	if !slices.Equal(removed, []string{"ai_agents.k.tools.gone"}) || len(kept.([]any)[0].(map[string]any)["tools"].([]any)) != 1 {
		t.Error(kept, removed)
	}
}

func TestPlannedNames(t *testing.T) {
	known := []keyedAgent{{Agent{ID: "1", Name: "Ana", Tools: []string{}, Version: 3}, "ana"}}
	entry := func(key, name string) *packageAgent {
		read := &packageAgent{}
		if err := payload.Convert(map[string]any{"key": key, "name": name, "record_type": "", "tier": ""}, read); err != nil {
			t.Fatal(err)
		}
		return read
	}
	if plan := planOf(entry("other", "ANA"), known); plan.item.Action != configuration.SkipConflict {
		t.Error(plan.item.Action)
	}
	if plan := planOf(entry("ana", "Ana"), known); plan.agent.ID != "1" || plan.agent.Version != 3 || plan.isNew {
		t.Errorf("%+v", plan)
	}
}

func TestIgnoredMessages(t *testing.T) {
	for _, sample := range []struct {
		kind    string
		told    map[string]any
		ignored bool
	}{
		{"message.sent", nil, true}, {"message.sent", map[string]any{"sent_by_user_id": "1"}, false},
		{"message.received", map[string]any{"handler": "bots"}, true}, {"message.received", map[string]any{"automatic": true}, true}, {"message.received", nil, false},
		{contract.StartRequested, nil, false},
	} {
		if ignored(sample.kind, sample.told) != sample.ignored {
			t.Errorf("%+v", sample)
		}
	}
}
