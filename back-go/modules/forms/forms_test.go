package forms

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"aphel/fault"
	"aphel/payload"
)

func fieldsOf(problems fault.Problems) (names []string) {
	for _, problem := range problems {
		names = append(names, problem.Field)
	}
	return names
}

func sample() *form {
	return &form{Name: "Contato", PublicID: "abc", Definition: definition{Fields: []formField{
		{Key: "nome", Label: "Nome", Kind: textField, Required: true, Target: new(fullName)},
		{Key: "email", Label: "E-mail", Kind: emailField, Target: new("email")},
		{Key: "fone", Label: "Telefone", Kind: phoneField},
		{Key: "plano", Label: "Plano", Kind: selectField, Options: []option{{"a", "Plano A"}, {"b", "Plano <B>"}}},
		{Key: "aceito", Label: "Aceito", Kind: checkboxField, Required: true},
	}}}
}

func TestBodiesAreReadByTheirKind(t *testing.T) {
	for _, known := range []struct {
		kind, body string
		wanted     map[string]any
	}{
		{"application/json; charset=utf-8", `{"a":"x","b":1e3}`, map[string]any{"a": "x", "b": json.Number("1000.0")}},
		{"text/plain", `{}`, map[string]any{}},
		{"application/vnd.x+json", `{"a":true}`, map[string]any{"a": true}},
		{"application/x-www-form-urlencoded", "nome=F%C3%A1bio+Lima&&x=%zz&y", map[string]any{"nome": "Fábio Lima", "x": "%zz", "y": ""}},
	} {
		got, err := parsed(known.kind, []byte(known.body))
		if err != nil || !reflect.DeepEqual(got, known.wanted) {
			t.Errorf("%s %s: %v, %v", known.kind, known.body, got, err)
		}
	}
	for kind, body := range map[string]string{"": `[]`, "application/json": `{} x`, "text/plain": `null`, "text/csv": `a,b`, "text/json": `{}`} {
		if _, err := parsed(kind, []byte(body)); err == nil || fault.From(err).CodeName() != codePayload {
			t.Errorf("%s %s: %v", kind, body, err)
		}
	}
	if _, err := parsed("application/json", make([]byte, largestSubmission+1)); err == nil || fault.From(err).CodeName() != codeTooLarge {
		t.Errorf("a body over the limit: %v", err)
	}
}

func TestSubmittedValues(t *testing.T) {
	known := sample().Definition
	values, problems := known.values(map[string]any{"nome": " Ana\x00\n ", "email": "ana@x.com", "fone": "(11) 98888-7777", "plano": "b", "aceito": "SIM"})
	if len(problems) > 0 || !reflect.DeepEqual(values, map[string]any{"nome": "Ana", "email": "ana@x.com", "fone": "(11) 98888-7777", "plano": "b", "aceito": true}) {
		t.Errorf("got %v, %v", values, problems)
	}
	_, problems = known.values(map[string]any{"nome": " ", "email": "a@b", "fone": "123", "plano": "z", "aceito": "nao"})
	if got := fieldsOf(problems); !reflect.DeepEqual(got, []string{"nome", "email", "fone", "plano", "aceito"}) {
		t.Errorf("got %v", got)
	}
}

func TestTheTrapNoticesOnlyFilledValues(t *testing.T) {
	for _, empty := range []any{nil, "", "  "} {
		if caught := trapped(map[string]any{honeypot: empty}); caught != nil {
			t.Errorf("%v was caught as %q", empty, *caught)
		}
	}
	if caught := trapped(map[string]any{honeypot: strings.Repeat("x", 300)}); caught == nil || len(*caught) != mostTrap {
		t.Errorf("got %v", caught)
	}
	if caught := trapped(map[string]any{honeypot: map[string]any{"a": true}}); caught == nil || *caught != `{"a":true}` {
		t.Errorf("got %v", caught)
	}
}

func TestDealTitles(t *testing.T) {
	values := map[string]any{"nome": "Ana  Maria", "aceito": true}
	for template, wanted := range map[string]string{
		"{{form}} - {{ nome }}": "Contato - Ana Maria", "{{nada}}": "Contato", "{{nome": "{{nome", "ok {{aceito}}": "ok sim", "": "Contato",
	} {
		if got := sample().title(template, values); got != wanted {
			t.Errorf("%q: %q, expected %q", template, got, wanted)
		}
	}
}

func TestOriginsAndAddresses(t *testing.T) {
	for written, wanted := range map[string]string{" HTTPS://Loja.com/ ": "https://loja.com", "http://localhost:3000": "http://localhost:3000"} {
		if got, valid := originOf(written); !valid || got != wanted {
			t.Errorf("%q: %q, %v", written, got, valid)
		}
	}
	for _, refused := range []string{"loja.com", "https://loja.com/pagina", "ftp://x"} {
		if _, valid := originOf(refused); valid {
			t.Errorf("%q was accepted", refused)
		}
	}
	for address, wanted := range map[string]bool{"https://x.com/ok?a=1": true, "https://": false, "javascript:x": false, "https://x.com/a b": false, `https://x.com/"`: false} {
		if webAddress(address) != wanted {
			t.Errorf("%q: expected %v", address, wanted)
		}
	}
}

func TestFieldRules(t *testing.T) {
	c := &checking{targets: []target{{Key: "first_name", Type: "text"}, {Key: "vip", Type: "checkbox"}}}
	c.field(0, &formField{Key: "Nome", Label: "", Kind: textField, Target: new("first_name")})
	c.field(1, &formField{Key: "plano", Label: "x", Kind: selectField, Target: new("first_name"), Required: true, Options: []option{{"a", "A"}, {"a", "B"}, {"", ""}}})
	c.field(2, &formField{Key: "plano", Label: "x", Kind: textField, Target: new("vip")})
	c.field(3, &formField{Key: "outro", Label: "x", Kind: textField, Target: new("nope")})
	wanted := []string{
		"fields.0.key", "fields.0.label", "fields.0.required", "fields.1.options.1.value", "fields.1.options.2", "fields.1.target",
		"fields.2.key", "fields.2.target", "fields.3.target",
	}
	if got := fieldsOf(c.problems); !reflect.DeepEqual(got, wanted) {
		t.Errorf("got %v", got)
	}
}

func TestRefusalPointsAtTheFormField(t *testing.T) {
	refused := fault.From(sample().refusal(fault.Field("invalid", "values.email", "taken")))
	if refused.CodeName() != codeSubmission || len(refused.Fields) != 1 || refused.Fields[0].Field != "email" {
		t.Errorf("got %+v", refused)
	}
	if refused := fault.From(sample().refusal(fault.Field("invalid", "pipeline_id", "x"))); refused.CodeName() != codeFailed {
		t.Errorf("got %+v", refused)
	}
}

func TestPagesEscapeWhatWasWritten(t *testing.T) {
	brand := usualBranding()
	page := sample().page(&pageState{values: map[string]any{"nome": `<script>"`}}, &brand)
	if strings.Contains(page, `<script>"`) || !strings.Contains(page, "Plano &lt;B&gt;") || !strings.Contains(page, honeypot) {
		t.Error("the page shows written text without escaping it")
	}
}

func TestContrastingText(t *testing.T) {
	if light, dark := contrasting("#ffffff"), contrasting("#000000"); light == dark || light == "#ffffff" {
		t.Errorf("got %s on white and %s on black", light, dark)
	}
}

func TestRequestsAreActiveUnlessToldOtherwise(t *testing.T) {
	for body, wanted := range map[string]bool{`{"name":"x"}`: true, `{"name":"x","is_active":false}`: false} {
		var request formRequest
		if err := payload.Decode([]byte(body), &request); err != nil || request.Active != wanted {
			t.Errorf("%s: %v, %v", body, request.Active, err)
		}
	}
}
