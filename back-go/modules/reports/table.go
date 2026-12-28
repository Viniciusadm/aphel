package reports

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	"aphel/clock"
	"aphel/contracts/exports"
	"aphel/field"
	"aphel/period"
	"aphel/query"
	"aphel/sheet"

	"github.com/shopspring/decimal"
)

type cell struct {
	text     string
	value    *decimal.Decimal
	currency bool
	ratio    bool
}

func (c cell) display() string {
	switch {
	case c.value == nil:
		return c.text
	case c.ratio:
		return percentage(*c.value)
	case c.currency:
		return grouped(c.value.RoundBank(2).StringFixed(2))
	}
	if -c.value.Exponent() > 4 && !c.value.Equal(c.value.Truncate(4)) {
		return grouped(c.value.RoundBank(4).StringFixed(4))
	}
	return grouped(c.value.String())
}

func percentage(ratio decimal.Decimal) string {
	percent := ratio.Shift(2).RoundBank(1)
	text := percent.StringFixed(1)
	if ratio.IsInteger() {
		text = percent.String()
	}
	sign := ""
	if percent.IsPositive() {
		sign = "+"
	}
	return sign + grouped(text) + "%"
}

func grouped(written string) string {
	digits, negative := strings.CutPrefix(written, "-")
	whole, fraction, fractional := strings.Cut(digits, ".")
	var shown strings.Builder
	if negative && strings.Trim(digits, "0.") != "" {
		shown.WriteByte('-')
	}
	for index, digit := range whole {
		if index > 0 && (len(whole)-index)%3 == 0 {
			shown.WriteByte('.')
		}
		shown.WriteRune(digit)
	}
	if fractional {
		shown.WriteString("," + fraction)
	}
	return shown.String()
}

func (c cell) exported() sheet.Cell {
	switch {
	case c.value == nil && c.text == "":
		return nil
	case c.value == nil:
		return c.text
	case c.ratio:
		return c.value.RoundBank(4).InexactFloat64()
	}
	return c.value.InexactFloat64()
}

type grid struct {
	headers []string
	rows    [][]cell
	totals  []cell
}

var functionLabels = map[query.Function]string{
	query.Count: "Quantidade", query.Sum: "Soma", "avg": "Média", "min": "Mínimo", "max": "Máximo",
}

func metricLabel(metric *query.MetricColumn) string {
	label := functionLabels[metric.Function]
	if named := cmp.Or(metric.FieldLabel, metric.Field); named != nil {
		return label + " de " + *named
	}
	return label
}

func bucketLabel(length *period.Granularity, value string) string {
	day, ok := clock.ParseDay(value)
	if !ok {
		return value
	}
	if length == nil {
		return day.Format("02/01/2006")
	}
	switch *length {
	case period.ByWeek:
		return "Semana de " + day.Format("02/01/2006")
	case period.ByMonth:
		return day.Format("01/2006")
	case period.ByQuarter:
		return fmt.Sprintf("%dº tri/%d", (day.Month()+2)/3, day.Year())
	case period.ByYear:
		return day.Format("2006")
	}
	return day.Format("02/01/2006")
}

func groupLabel(column *query.GroupColumn, group *query.GroupValue) string {
	switch {
	case group.Label != nil && *group.Label != "":
		return *group.Label
	case group.Value == nil:
		return "(vazio)"
	case column.Type == field.Date || column.Type == field.DateTime:
		return bucketLabel(column.Granularity, *group.Value)
	case column.Type == field.Checkbox && *group.Value == "true":
		return "Sim"
	case column.Type == field.Checkbox:
		return "Não"
	}
	return *group.Value
}

func valueAt(values []*decimal.Decimal, index int) *decimal.Decimal {
	if index < len(values) {
		return values[index]
	}
	return nil
}

func variation(current, previous *decimal.Decimal) cell {
	if current == nil || previous == nil || previous.IsZero() {
		return cell{}
	}
	return cell{value: new(current.Sub(*previous).Div(previous.Abs())), ratio: true}
}

func (g *grid) line(result *query.Aggregated, line []cell, values, previous []*decimal.Decimal) []cell {
	for index := range result.Metrics {
		metric := &result.Metrics[index]
		money := metric.FieldType != nil && *metric.FieldType == field.Currency && metric.Function != query.Count
		current := valueAt(values, index)
		line = append(line, cell{value: current, currency: money})
		if result.Previous != nil {
			before := valueAt(previous, index)
			line = append(line, cell{value: before, currency: money}, variation(current, before))
		}
	}
	return line
}

func gridOf(result *query.Aggregated) *grid {
	built := &grid{}
	for index := range result.Groups {
		built.headers = append(built.headers, result.Groups[index].Label)
		built.totals = append(built.totals, cell{})
	}
	if len(built.totals) > 0 {
		built.totals[0].text = "Total"
	}
	for index := range result.Metrics {
		label := metricLabel(&result.Metrics[index])
		built.headers = append(built.headers, label)
		if result.Previous != nil {
			built.headers = append(built.headers, label+" (anterior)", label+" (variação)")
		}
	}
	for index := range result.Rows {
		row := &result.Rows[index]
		line := make([]cell, len(row.Groups))
		for place := range row.Groups {
			line[place].text = groupLabel(&result.Groups[place], &row.Groups[place])
		}
		built.rows = append(built.rows, built.line(result, line, row.Values, row.Previous))
	}
	built.totals = built.line(result, built.totals, result.Totals.Values, result.Totals.Previous)
	return built
}

func (g *grid) encode(format exports.Format) ([]byte, error) {
	lines := g.rows
	if len(g.totals) > 0 && g.totals[0].text != "" {
		lines = append(lines[:len(lines):len(lines)], g.totals)
	}
	rows := make([][]sheet.Cell, len(lines))
	for index, line := range lines {
		for _, one := range line {
			rows[index] = append(rows[index], one.exported())
		}
	}
	if format == exports.CSV {
		return sheet.CSV(g.headers, rows, ';'), nil
	}
	return sheet.XLSX(g.headers, rows)
}

func rangeText(within *query.Range, layout, to string) string {
	shown := func(written string) string {
		day, err := time.Parse(time.DateOnly, written)
		if err != nil {
			return written
		}
		return day.Format(layout)
	}
	return shown(within.From) + " " + to + " " + shown(within.To)
}
