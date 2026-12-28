package reports

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"aphel/contracts/exports"
	"aphel/fault"
	"aphel/field"
	"aphel/files"
	"aphel/mail"
	"aphel/period"
	"aphel/query"

	"github.com/shopspring/decimal"
)

func number(text string) *decimal.Decimal {
	value := decimal.RequireFromString(text)
	return &value
}

func TestDisplay(t *testing.T) {
	for _, known := range []struct {
		shown cell
		want  string
	}{
		{cell{text: "Ana"}, "Ana"},
		{cell{}, ""},
		{cell{value: number("1234567.5"), currency: true}, "1.234.567,50"},
		{cell{value: number("-1234.567"), currency: true}, "-1.234,57"},
		{cell{value: number("-0.001"), currency: true}, "0,00"},
		{cell{value: number("1500.00")}, "1.500"},
		{cell{value: number("2.5000")}, "2,5"},
		{cell{value: number("3.333333")}, "3,3333"},
		{cell{value: number("0.5"), ratio: true}, "+50,0%"},
		{cell{value: number("-0.255"), ratio: true}, "-25,5%"},
		{cell{value: number("12"), ratio: true}, "+1.200%"},
		{cell{value: number("0"), ratio: true}, "0%"},
	} {
		if got := known.shown.display(); got != known.want {
			t.Errorf("%+v: %q, want %q", known.shown, got, known.want)
		}
	}
}

func TestGroupLabels(t *testing.T) {
	for _, known := range []struct {
		column query.GroupColumn
		value  query.GroupValue
		want   string
	}{
		{query.GroupColumn{}, query.GroupValue{Value: new("x"), Label: new("Ana")}, "Ana"},
		{query.GroupColumn{}, query.GroupValue{Value: new("x"), Label: new("")}, "x"},
		{query.GroupColumn{}, query.GroupValue{}, "(vazio)"},
		{query.GroupColumn{Type: field.Checkbox}, query.GroupValue{Value: new("true")}, "Sim"},
		{query.GroupColumn{Type: field.Checkbox}, query.GroupValue{Value: new("false")}, "Não"},
		{query.GroupColumn{Type: field.Date}, query.GroupValue{Value: new("2026-05-04")}, "04/05/2026"},
		{query.GroupColumn{Type: field.Date, Granularity: new(period.ByWeek)}, query.GroupValue{Value: new("2026-05-04")}, "Semana de 04/05/2026"},
		{query.GroupColumn{Type: field.DateTime, Granularity: new(period.ByMonth)}, query.GroupValue{Value: new("2026-05-01")}, "05/2026"},
		{query.GroupColumn{Type: field.Date, Granularity: new(period.ByQuarter)}, query.GroupValue{Value: new("2026-04-01")}, "2º tri/2026"},
		{query.GroupColumn{Type: field.Date, Granularity: new(period.ByYear)}, query.GroupValue{Value: new("2026-01-01")}, "2026"},
		{query.GroupColumn{Type: field.Date}, query.GroupValue{Value: new("?")}, "?"},
	} {
		if got := groupLabel(&known.column, &known.value); got != known.want {
			t.Errorf("%q, want %q", got, known.want)
		}
	}
}

func compared() *query.Aggregated {
	return &query.Aggregated{
		Groups:  []query.GroupColumn{{Label: "Dono"}, {Label: "Etapa"}},
		Metrics: []query.MetricColumn{{Function: query.Count}, {Function: query.Sum, FieldLabel: new("Valor"), FieldType: new(field.Currency)}},
		Rows: []query.Row{{
			Groups: []query.GroupValue{{Value: new("a"), Label: new("Ana <1>")}, {}}, Values: []*decimal.Decimal{number("3"), number("10")},
			Previous: []*decimal.Decimal{number("0"), number("-5")},
		}},
		Totals:   query.Totals{Values: []*decimal.Decimal{number("3"), number("10")}},
		Period:   &query.Range{From: "2026-05-01", To: "2026-05-31"},
		Previous: &query.Range{From: "2026-04-01", To: "2026-04-30"},
	}
}

func TestGridAndLetter(t *testing.T) {
	result := compared()
	built := gridOf(result)
	headers := "Dono|Etapa|Quantidade|Quantidade (anterior)|Quantidade (variação)|Soma de Valor|Soma de Valor (anterior)|Soma de Valor (variação)"
	if got := strings.Join(built.headers, "|"); got != headers {
		t.Error(got)
	}
	shown := func(line []cell) string { _, text := displayed(line, ""); return strings.ReplaceAll(text, "\t", "|") }
	if got := shown(built.rows[0]); got != "Ana <1>|(vazio)|3|0||10,00|-5,00|+300%" {
		t.Error(got)
	}
	if got := shown(built.totals); got != "Total||3|||10,00||" {
		t.Error(got)
	}
	content, err := built.encode(exports.CSV)
	if err != nil || !strings.Contains(string(content), "Ana <1>;(vazio);3;0;;10;-5;3") || len(built.rows) != 1 {
		t.Error(string(content), err)
	}
	for language, wanted := range map[string][]string{
		"pt-BR": {"Relatório: Funil", "Período: 01/05/2026 a 31/05/2026.", "Comparado com: 01/04/2026 a 30/04/2026."},
		"en":    {"Report: Funil", "Period: May 1, 2026 to May 31, 2026.", "Compared with: Apr 1, 2026 to Apr 30, 2026."},
	} {
		message, err := write(&letter{brand: mail.Brand{Product: "Aphel"}, recipient: &person{name: "Ana", email: "a@b.c", locale: &language}, report: "Funil", result: result, link: "https://x/y", note: attachedNote})
		if err != nil || message.Subject != wanted[0] || !strings.Contains(message.Text, wanted[1]+"\n"+wanted[2]) || !strings.Contains(message.HTML, "Ana &lt;1&gt;") {
			t.Error(message, err)
		}
	}
}

func TestDefinitionIsNormalised(t *testing.T) {
	for sent, want := range map[string]string{
		`{"record_type":"a.b"}`: `{"record_type":"a.b","metrics":[{"fn":"count"}],"compare_to_previous":false,"archived":"exclude"}`,
		`{"record_type":"a.b","group_by":[],"metrics":[{"fn":"sum","field":"x"}],"sort":[],"limit":5,"archived":"include"}`: `{"record_type":"a.b","metrics":[{"fn":"sum","field":"x"}],"compare_to_previous":false,"limit":5,"archived":"include"}`,
	} {
		var wanted query.Aggregate
		if err := json.Unmarshal([]byte(sent), &wanted); err != nil {
			t.Fatal(err)
		}
		known, err := defined(&wanted)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := json.Marshal(known); err != nil || string(got) != want {
			t.Error(string(got), err)
		}
	}
}

func TestOverrides(t *testing.T) {
	bare, dated := definition{}, definition{query.Aggregate{Period: &query.AggregatePeriod{Field: "created_at", Preset: new("year")}}}
	if _, err := bare.overridden(&overrides{Preset: new("month")}); !fault.Is(err, codePeriodRequired) {
		t.Error(err)
	}
	if wanted, err := bare.overridden(&overrides{Preset: new(" "), Compare: new(true)}); err != nil || !wanted.Compare || wanted.Period != nil {
		t.Error(wanted, err)
	}
	wanted, err := dated.overridden(&overrides{From: new("2026-01-01")})
	if err != nil || *wanted.Period.Preset != "custom" || *wanted.Period.From != "2026-01-01" || wanted.Period.To != nil || *dated.Period.Preset != "year" {
		t.Error(wanted, err)
	}
	if wanted, _ := dated.overridden(&overrides{Preset: new("week"), From: new("2026-01-01")}); *wanted.Period.Preset != "week" || wanted.Period.From != nil {
		t.Error(wanted)
	}
}

func TestNextRun(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	at := func(text string) time.Time {
		moment, err := time.ParseInLocation("2006-01-02 15:04", text, zone)
		if err != nil {
			t.Fatal(err)
		}
		return moment
	}
	for _, known := range []struct {
		row         schedule
		after, want string
	}{
		{schedule{Frequency: daily, Hour: 8}, "2026-05-04 07:59", "2026-05-04 08:00"},
		{schedule{Frequency: daily, Hour: 8}, "2026-05-04 08:00", "2026-05-05 08:00"},
		{schedule{Frequency: weekly, Weekday: new(uint8(7)), Hour: 8, Minute: 30}, "2026-05-04 09:00", "2026-05-10 08:30"},
		{schedule{Frequency: weekly, Weekday: new(uint8(1)), Hour: 8}, "2026-05-04 09:00", "2026-05-11 08:00"},
		{schedule{Frequency: monthly, DayOfMonth: new(uint8(31)), Hour: 23}, "2026-01-31 23:00", "2026-02-28 23:00"},
		{schedule{Frequency: monthly, DayOfMonth: new(uint8(31)), Hour: 23}, "2026-02-28 23:30", "2026-03-31 23:00"},
		{schedule{Frequency: daily, Hour: 2, Minute: 30}, "2026-03-07 12:00", "2026-03-08 03:30"},
	} {
		if got := known.row.next(zone, at(known.after)); !got.Equal(at(known.want)) {
			t.Errorf("%+v after %s: %s", known.row, known.after, got.In(zone))
		}
	}
}

func TestStem(t *testing.T) {
	for name, want := range map[string]string{
		"Vendas/2026: é": "Vendas_2026_ é", " ": "relatorio", strings.Repeat("á", 120): strings.Repeat("á", longestStem),
	} {
		if got := stem(name); got != want {
			t.Errorf("%q: %q", name, got)
		}
	}
}

func TestScheduleTiming(t *testing.T) {
	row := schedule{Frequency: weekly, Hour: 24, Minute: 60, DayOfMonth: new(uint8(3))}
	row.settle()
	var problems fault.Problems
	row.checkTiming(&problems)
	if row.DayOfMonth != nil || len(problems) != 3 {
		t.Error(row, problems)
	}
	problems = nil
	if ids := recipientsOf([]string{"x", "0192F0C4-7D0E-7A8A-9F3E-3C2B1A0D9E8F", "0192f0c4-7d0e-7a8a-9f3e-3c2b1a0d9e8f"}, &problems); len(ids) != 1 || !problems.On("recipients.0") {
		t.Error(ids, problems)
	}
	named := (&schedule{Recipients: []string{"a", "b"}}).naming(map[string]string{"b": "Bia"})
	if len(named.Recipients) != 1 || named.Recipients[0] != (files.User{ID: "b", Name: "Bia"}) {
		t.Error(named.Recipients)
	}
}
