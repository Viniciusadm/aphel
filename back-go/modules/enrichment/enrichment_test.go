package enrichment

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"aphel/fault"
	"aphel/module"
	"aphel/record"
)

func TestFullAddressSkipsWhatIsMissing(t *testing.T) {
	for wanted, data := range map[string]map[string]string{
		"Rua A, 10 - Sala 2 - Centro - Santos/SP - 11000-000": {
			"address_street": "Rua A", "address_number": "10", "address_complement": "Sala 2", "address_district": "Centro",
			"address_city": "Santos", "address_state": "SP", "address_postal_code": "11000-000",
		},
		"10 - SP": {"address_number": "10", "address_state": "SP"},
		"":        {},
	} {
		if got := fullAddress(data); got != wanted {
			t.Errorf("got %q, wanted %q", got, wanted)
		}
	}
}

func TestTargetsUseEachFieldOnce(t *testing.T) {
	mapped := targets(module.Settings{"field_legal_name": "industry", "field_activity": "industry", "field_phone": "tax_id", "field_email": " email "})
	fields := map[string]string{}
	for _, one := range mapped {
		fields[one.item] = one.field
	}
	if fields["legal_name"] != "industry" || fields["activity"] != "" || fields["phone"] != "" || fields["email"] != "email" || fields[cnpjItem] != cnpjField {
		t.Errorf("got %v", fields)
	}
}

func TestCleanedKeepsShortTextsAndNumbers(t *testing.T) {
	got := cleaned(map[string]any{"a": " x ", "b": int64(3), "c": true, "d": "", "e": nil})
	if !reflect.DeepEqual(got, map[string]string{"a": "x", "b": "3"}) {
		t.Errorf("got %v", got)
	}
}

func contributed(name, data, output string) source {
	return source{Contribution: module.Contribution{Name: name, Data: json.RawMessage(data), Call: func(context.Context, any) (json.RawMessage, error) {
		return json.RawMessage(output), nil
	}}}
}

func TestAskReadsAnswersAndProblems(t *testing.T) {
	for output, code := range map[string]string{
		`{"error":{"code":"not_found"}}`:                codeNotFound,
		`{"error":{"code":"rate_limited"}}`:             codeSourceLimited,
		`{"error":{"code":"x","message":"fora do ar"}}`: codeUnavailable,
		`{"data":{}}`: codeNotFound,
	} {
		known := contributed("a", "{}", output)
		if _, err := known.ask(t.Context(), byCNPJ, "1"); !fault.Is(err, code) {
			t.Errorf("%s gave %v", output, err)
		}
	}
	known := contributed("nome", "{}", `{"source":" ","data":{"legal_name":"X"}}`)
	if found, err := known.ask(t.Context(), byCNPJ, "1"); err != nil || found.Source != "nome" || found.Data["legal_name"] != "X" {
		t.Errorf("got %v %v", found, err)
	}
}

func TestValuesComeFromSystemAndCustomFields(t *testing.T) {
	company := record.Values{"phone": nil, "email": "a@b.c", "custom_fields": record.Values{"legal": "X"}}
	if currentValue(company, "email") != "a@b.c" || currentValue(company, "legal") != "X" || currentValue(company, "phone") != nil {
		t.Error("the current values are wrong")
	}
	if !same(" X ", "X") || same(nil, "X") || !blank(" ") || blank(int64(0)) {
		t.Error("the comparison of values is wrong")
	}
	if !slices.Contains(itemKeys(), cnpjItem) || formatCNPJ("11222333000181") != "11.222.333/0001-81" || formatCNPJ("1") != "1" {
		t.Error("the identifiers are wrong")
	}
}
