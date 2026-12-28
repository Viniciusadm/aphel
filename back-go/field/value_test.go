package field

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"aphel/payload"

	"github.com/shopspring/decimal"
)

const (
	firstID  = "0190a0a0-0000-7000-8000-000000000001"
	secondID = "0190a0a0-0000-7000-8000-000000000002"
)

func configured(t *testing.T, text string) Config {
	t.Helper()
	config, err := ReadConfig([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return config
}

func written(t *testing.T, text string) any {
	t.Helper()
	var value any
	if err := payload.Decode([]byte(text), &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func TestParseAndWriteBack(t *testing.T) {
	options := []Option{{ID: secondID, Value: "late", Position: 2, Active: true}, {ID: firstID, Value: "early", Position: 1, Active: true}, {ID: "x", Value: "old"}}
	for _, known := range []struct {
		name, config, value, want string
		kind                      Type
	}{
		{"blank text is empty", `{}`, `"   "`, `null`, Text},
		{"text is trimmed", `{}`, `"  a b "`, `"a b"`, Text},
		{"number written as text", `{}`, `"10.50"`, `10.5`, Number},
		{"whole number stays whole", `{}`, `7`, `7`, Number},
		{"checkbox", `{}`, `false`, `false`, Checkbox},
		{"date", `{}`, `"2026-02-28"`, `"2026-02-28"`, Date},
		{"moment turns to UTC", `{}`, `"2026-02-28T10:00:00-03:00"`, `"2026-02-28T13:00:00Z"`, DateTime},
		{"moment keeps milliseconds", `{}`, `"2026-02-28T10:00:00.120Z"`, `"2026-02-28T10:00:00.120Z"`, DateTime},
		{"email is folded", `{}`, `" Ana@Example.COM "`, `"ana@example.com"`, Email},
		{"phone of the default country", `{}`, `"(11) 98765-4321"`, `"+5511987654321"`, Phone},
		{"masked document", `{"mask":"cpf_cnpj"}`, `"529.982.247-25"`, `"52998224725"`, Text},
		{"option", `{}`, `"early"`, `"early"`, Select},
		{"options follow their positions once", `{}`, `["late","early","late"]`, `["early","late"]`, MultiSelect},
		{"empty list", `{}`, `[]`, `null`, MultiSelect},
	} {
		t.Run(known.name, func(t *testing.T) {
			definition := Definition{Type: known.kind, Config: configured(t, known.config), Options: options}
			parsed, err := definition.Parse(written(t, known.value))
			if err != nil {
				t.Fatal(err)
			}
			got, err := json.Marshal(definition.JSON(parsed))
			if err != nil || string(got) != known.want {
				t.Fatalf("got %s (%v), want %s", got, err, known.want)
			}
		})
	}
}

func TestParseRefuses(t *testing.T) {
	options := []Option{{ID: firstID, Value: "old"}}
	for _, known := range []struct {
		config, value, problem string
		kind                   Type
	}{
		{`{}`, `5`, expectedText, Text},
		{`{"max_length":3}`, `"ação!"`, "must have at most 3 characters", Text},
		{`{"pattern":"^[a-z]+$"}`, `"A1"`, "does not match the expected format", Text},
		{`{}`, `"dez"`, "must be a number", Number},
		{`{}`, `1000000000000000000`, "is out of the supported range", Number},
		{`{"min":2}`, `1`, "must be greater than or equal to 2", Number},
		{`{"max":2}`, `3`, "must be less than or equal to 2", Number},
		{`{}`, `1.234`, "must have at most 2 decimal places", Currency},
		{`{}`, `"true"`, "must be true or false", Checkbox},
		{`{}`, `"2026-02-30"`, "must be a date in the format YYYY-MM-DD", Date},
		{`{}`, `"2026-02-28 10:00"`, "must be an RFC 3339 date and time", DateTime},
		{`{}`, `"new"`, `option "new" does not exist`, Select},
		{`{}`, `"old"`, `option "old" is inactive`, Select},
		{`{}`, `"old"`, expectedList, MultiSelect},
		{`{}`, `"ftp://example.com"`, "must be a valid http or https URL", URL},
		{`{}`, `"ana@example"`, "must be a valid email address", Email},
		{`{}`, `"nope"`, InvalidReference, User},
	} {
		definition := Definition{Type: known.kind, Config: configured(t, known.config), Options: options}
		if _, err := definition.Parse(written(t, known.value)); err == nil || err.Error() != known.problem {
			t.Errorf("%s %s: got %v, want %s", known.kind, known.value, err, known.problem)
		}
	}
}

func TestMasks(t *testing.T) {
	for _, known := range []struct {
		text, want string
		normalize  normalizer
		valid      bool
	}{
		{"529.982.247-25", "52998224725", cpfOrCNPJ, true},
		{"529.982.247-26", "", cpfOrCNPJ, false},
		{"111.111.111-11", "", cpfOrCNPJ, false},
		{"11.222.333/0001-81", "11222333000181", cpfOrCNPJ, true},
		{"12.ABC.345/01DE-35", "12ABC34501DE35", cpfOrCNPJ, true},
		{"sp", "SP", state, true},
		{"XX", "", state, false},
		{"5.102", "5102", cfop, true},
		{"8102", "", cfop, false},
		{"24:00", "24:00", hour, true},
		{"24:01", "", hour, false},
		{"0830", "08:30", hour, true},
		{"12,5", "12.5", percent, true},
		{"100.01", "", percent, false},
		{"1e1", "", percent, false},
	} {
		got, valid := known.normalize(known.text)
		if valid != known.valid || valid && got != known.want {
			t.Errorf("%s: got %q %v", known.text, got, valid)
		}
	}
	if code, ok := CompleteCNPJ("112223330001"); !ok || code != "11222333000181" {
		t.Errorf("got %q %v", code, ok)
	}
}

func TestConfigProblems(t *testing.T) {
	for _, known := range []struct {
		kind         Type
		config, path string
	}{
		{Text, `{"min":1}`, "min"},
		{Number, `{"min":3,"max":2}`, "min"},
		{Number, `{"decimals":7}`, "decimals"},
		{Currency, `{"currency":"real"}`, "currency"},
		{Text, `{"max_length":0}`, "max_length"},
		{Text, `{"pattern":"("}`, "pattern"},
		{Phone, `{"default_country":"ZZ"}`, "default_country"},
		{Record, `{}`, "target_record_type"},
	} {
		config, problems := ParseConfig(written(t, known.config))
		if problems = append(problems, config.Problems(known.kind)...); len(problems) != 1 || problems[0].Field != known.path {
			t.Errorf("%s %s: got %v", known.kind, known.config, problems)
		}
	}
	if _, problems := ParseConfig(map[string]any{"nope": true, "expression": "1"}); len(problems) != 2 {
		t.Errorf("got %v", problems)
	}
}

func TestConfigSurvivesStorage(t *testing.T) {
	text := `{"decimals":2,"max":10.5,"min":1}`
	config := configured(t, text)
	got, err := json.Marshal(config.JSON())
	if err != nil || string(got) != text {
		t.Fatalf("got %s (%v)", got, err)
	}
	if config.AllowedDecimals(Number) != 2 || (&Config{}).AllowedDecimals(Number) != mostDecimals || (&Config{}).AllowedDecimals(Currency) != currencyDecimals {
		t.Fatal("wrong number of decimals")
	}
	if !config.Max.Equal(decimal.RequireFromString("10.5")) {
		t.Fatalf("got %s", config.Max)
	}
}

func TestMomentText(t *testing.T) {
	base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for extra, want := range map[time.Duration]string{0: "05Z", 7 * time.Millisecond: "05.007Z", 7 * time.Microsecond: "05.000007Z"} {
		if got := MomentText(base.Add(extra)); !strings.HasSuffix(got, ":"+want) {
			t.Errorf("got %s, want %s", got, want)
		}
	}
}

func TestIdentifier(t *testing.T) {
	for text, want := range map[string]bool{"a": true, "tax_id2": true, "": false, "2a": false, "A": false, "a-b": false, "a_": false, "a__b": false} {
		if got := Identifier(text, 7); got != want {
			t.Errorf("%q: got %v", text, got)
		}
	}
	if Identifier("abcdef", 5) {
		t.Error("longer than allowed")
	}
}
