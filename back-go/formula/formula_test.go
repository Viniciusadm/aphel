package formula

import (
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

type names struct{}

func (names) Field(key string) (Kind, string, bool) {
	kinds := map[string]Kind{"amount": Number, "title": Text, "closes": Date, "won": Boolean, "owner": Null}
	kind, known := kinds[key]
	return kind, "user", known
}

func (names) Relation(key string) bool { return key == "items" }

func (names) RelatedField(_, key string) bool { return key == "total" }

func day(written string) time.Time {
	parsed, _ := time.Parse("2006-01-02", written)
	return parsed
}

func sample() *Values {
	return &Values{
		Fields:     map[string]any{"amount": decimal.RequireFromString("10.5"), "title": " Ação ", "closes": day("2026-03-10"), "won": true},
		Aggregates: map[Aggregate]any{{"sum", "items", "total"}: decimal.NewFromInt(7)},
		Today:      day("2026-03-01"),
	}
}

func TestEvaluation(t *testing.T) {
	for source, expected := range map[string]string{
		"1 + 2 * 3":                             "7",
		"-2 * -(3 - 1)":                         "4",
		"10 / 3":                                "3.3333333333333333333333333333",
		"100 / 3":                               "33.333333333333333333333333333",
		"1 / 0":                                 "",
		"999999999999999999 + 1":                "",
		"round(2.5)":                            "3",
		"round(-1.005, 2)":                      "-1.01",
		"floor(-1.2) + ceil(1.2)":               "0",
		"days_until(closes)":                    "9",
		"closes - 10":                           "2026-02-28",
		"add_days(today(), 1.9)":                "2026-03-02",
		"days_between(today(), closes)":         "9",
		"if(amount > 10 and won, 'sim', 'não')": "sim",
		"not won or amount <> 10.5":             "false",
		"title = 'x' == false":                  "true",
		"concat(title, 1.50, won, null)":        " Ação 1.5true",
		"len(title)":                            "6",
		"coalesce(null, '  ', title)":           " Ação ",
		"is_empty('  ')":                        "true",
		"null = ''":                             "true",
		"null < 1":                              "",
		"sum(items.total) + count(items)":       "7",
		"avg(items.total)":                      "",
		"max(1, amount, null)":                  "10.5",
		"min(closes, today())":                  "2026-03-01",
		`upper("a\"b")`:                         `A"B`,
	} {
		compiled, errors := Compile(source, names{})
		if errors != nil {
			if expected != "" {
				t.Errorf("%s: %v", source, errors[0])
			}
			continue
		}
		if found := AsText(compiled.Expression.Evaluate(sample())); found != expected {
			t.Errorf("%s: %q instead of %q", source, found, expected)
		}
	}
}

func TestErrors(t *testing.T) {
	for source, expected := range map[string]string{
		"":                                 "at position 1: the expression is empty",
		"1 +":                              "at position 4: the expression ended unexpectedly",
		"1 # 2":                            "at position 3: unexpected character '#'",
		"'abc":                             "at position 1: text is not closed",
		"1 1.50":                           "at position 3: unexpected 1.50",
		"nope + 1":                         "at position 1: unknown field nope",
		"owner = 1":                        "at position 1: user fields such as owner cannot be used in formulas",
		"title + 1":                        "at position 1: use concat(...) to join texts",
		"won > true":                       "at position 1: > cannot combine boolean and boolean",
		"amount and won":                   "at position 1: and cannot combine number and boolean",
		"foo(1)":                           "at position 1: unknown function foo",
		"round()":                          "at position 1: round expects 1 to 2 arguments but received 0",
		"concat()":                         "at position 1: concat expects at least 1 arguments but received 0",
		"if(1, 2, 3)":                      "at position 4: expected boolean but found number",
		"if(won, 2, 'a')":                  "at position 1: if mixes number and text",
		"max('a', 'b')":                    "at position 1: max works with numbers or dates, not text",
		"items.total":                      "at position 1: items.… can only be used inside count, sum, avg, min or max",
		"sum(items)":                       "at position 5: sum expects a related field such as sum(items.total)",
		"count(1)":                         "at position 7: count expects a relation such as count(items)",
		"count(rows)":                      "at position 7: unknown relation rows",
		"sum(items.name)":                  "at position 5: items has no numeric field name",
		"99999999999999999999999999999999": "at position 1: invalid number 99999999999999999999999999999999",
		strings.Repeat("(", 40) + "1":      "at position 34: the expression must nest at most 32 levels",
	} {
		_, errors := Compile(source, names{})
		if len(errors) == 0 || errors[0].Describe() != expected {
			t.Errorf("%s: %v", source, errors)
		}
	}
}

func TestDependencies(t *testing.T) {
	compiled, errors := Compile("if(days_since(closes) > 3, count(items.total), amount)", names{})
	if errors != nil {
		t.Fatal(errors[0])
	}
	if !compiled.UsesToday || !compiled.Fields["closes"] || !compiled.Fields["amount"] || !compiled.Aggregates[Aggregate{"count", "items", ""}] || compiled.Kind != Number {
		t.Errorf("%+v", compiled)
	}
}
