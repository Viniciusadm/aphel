package triage

import (
	"encoding/json"
	"slices"
	"testing"

	"aphel/contracts/services"
	"aphel/modules/tickets/parties"
)

func TestPatterns(t *testing.T) {
	if found := patterns(" Ana@Example.com "); !slices.Equal(found, []string{"ana@example.com", "@example.com"}) {
		t.Error(found)
	}
	for pattern, valid := range map[string]bool{
		"@example.com": true, "ana@example.com": true, "ana@example": false, "5511999990000": true, "123": false, "a b@c.com": false, "": false,
	} {
		if validPattern(pattern) != valid {
			t.Errorf("%q", pattern)
		}
	}
}

func TestMachinesAreRecognised(t *testing.T) {
	for _, sample := range []struct{ kind, sender, expected string }{
		{bulkMessage, "ana@example.com", bulkMail}, {"text", "NoReply@example.com", automaticSender}, {"text", "noreply", ""}, {"text", "ana@example.com", ""},
	} {
		received := &Received{MessageType: sample.kind, Sender: sample.sender, Automatic: []string{"noreply"}}
		if found := received.machine(); found != sample.expected {
			t.Errorf("%+v: %q", sample, found)
		}
	}
}

func TestReasons(t *testing.T) {
	for _, sample := range []struct {
		stored, reason string
		decided        bool
		expected       string
	}{
		{"", "", false, byAI}, {unknownReply, "r", true, "r"}, {bulkMail, "r", true, "r"}, {bulkMail, "r", false, bulkMail}, {bulkMail, "", true, bulkMail},
	} {
		if found := reasonFor(sample.stored, sample.reason, sample.decided); found != sample.expected {
			t.Errorf("%+v: %q", sample, found)
		}
	}
	if usualCategory(bulkMail) != promotion || usualCategory(automaticSender) != internal || usualCategory("") != request {
		t.Error("category")
	}
}

func TestPartsKeepOnlyKnownServices(t *testing.T) {
	const known, other = "0192f0c4-7d0e-7a8a-9f3e-3c2b1a0d9e8f", "0192f0c4-7d0e-7a8a-9f3e-3c2b1a0d9e80"
	answer := json.RawMessage(`{"pedidos":[{"service_id":"` + known + `","empresa_id":"x","assunto":" Nota ","resumo":" a "},
		{"service_id":"` + other + `","assunto":"b","resumo":"b"},{"service_id":"` + known + `","assunto":" ","resumo":"c"},7,
		{"service_id":"` + known + `","empresa_id":"c","assunto":"d","resumo":"d"}]}`)
	parts := partsIn(answer, []services.Service{{ID: known}}, []parties.Company{{ID: "c"}})
	expected := []part{{known, "", "Nota", "a"}, {known, "c", "d", "d"}}
	if !slices.Equal(parts, expected) {
		t.Errorf("%+v", parts)
	}
	if partsIn(json.RawMessage(`[]`), nil, nil) != nil {
		t.Error("not an object")
	}
}
