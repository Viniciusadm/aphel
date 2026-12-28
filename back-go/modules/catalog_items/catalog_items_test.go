package catalog_items

import (
	"testing"

	lines "aphel/contracts/line_items"
	"aphel/fault"
	"aphel/record"
)

func TestParsers(t *testing.T) {
	for _, known := range []struct {
		parse  func(string) (any, error)
		text   string
		wanted any
	}{
		{price, "10.5", 10.5}, {price, "10.555", 10.56}, {price, "-1", nil}, {price, "abc", nil},
		{currency, " usd ", "USD"}, {currency, "real", nil},
		{term, "12", int64(12)}, {term, "0", nil}, {term, "601", nil}, {term, "1.5", nil},
	} {
		got, err := known.parse(known.text)
		if got != known.wanted || (err == nil) != (known.wanted != nil) {
			t.Errorf("%q became %v (%v), wanted %v", known.text, got, err, known.wanted)
		}
	}
}

func TestCompleteFillsWhatIsMissing(t *testing.T) {
	draft := &record.Draft{Mode: record.Updating, Values: record.Values{priceField: nil, recurrenceField: string(lines.Once), termField: int64(6), codeField: "A-1"},
		Before: &record.Snapshot{Values: record.Values{currencyField: "USD", activeField: false, codeField: "A-1"}}}
	if _, err := complete(t.Context(), nil, draft, &fault.Problems{}); err != nil {
		t.Fatal(err)
	}
	for key, wanted := range map[string]any{priceField: int64(0), currencyField: "USD", activeField: false, termField: nil} {
		if draft.Values[key] != wanted {
			t.Errorf("%s is %v, wanted %v", key, draft.Values[key], wanted)
		}
	}
}

func TestPayloads(t *testing.T) {
	write := &record.Write{Values: record.Values{nameField: "Plano", codeField: "P", priceField: 1.5, currencyField: "BRL", unitField: "un"}}
	if payloadOf("updated", write) != nil {
		t.Error("an update announces only its changes")
	}
	if created := payloadOf("created", write).(map[string]any); len(created) != 4 || created[codeField] != "P" {
		t.Errorf("created with %v", created)
	}
	if deleted := payloadOf("deleted", write).(map[string]any); len(deleted) != 1 {
		t.Errorf("deleted with %v", deleted)
	}
}
