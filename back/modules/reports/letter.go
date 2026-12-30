package reports

import (
	_ "embed"
	"fmt"
	"strings"
	"text/template"

	"aphel/mail"
	"aphel/query"
)

const mostShown = 50

//go:embed letter.html
var letterSource string

var letterPage = template.Must(template.New("report").Funcs(template.FuncMap{"escape": mail.Escape}).Parse(strings.ReplaceAll(letterSource, "\n", "")))

type note [2]string

var (
	attachedNote    = note{"A planilha completa vai em anexo.", "The full spreadsheet is attached."}
	heavyNote       = note{"A planilha ficou grande demais para ir em anexo; baixe-a pelo link abaixo.", "The spreadsheet is too large to attach; download it from the link below."}
	unavailableNote = note{"Não foi possível gerar a planilha em anexo; baixe-a pelo link abaixo.", "The spreadsheet could not be attached; download it from the link below."}
)

type letter struct {
	brand     mail.Brand
	recipient *person
	report    string
	result    *query.Aggregated
	link      string
	note      note
}

type shownCell struct{ Side, Weight, Text string }

type letterView struct {
	Language, Header, Greeting, Empty, Link, Color, Action, Footer, Signature string

	Lines, Headers []string
	Rows           [][]shownCell
	Width          int
}

func (l *letter) lines(locale mail.Locale, shown, total int) []string {
	name, truncated := l.brand.Product, l.result.Truncated
	lines := []string{fmt.Sprintf(locale.Pick(
		"Segue o relatório \"%s\" calculado com as suas permissões no %s.", "Here is the report \"%s\", calculated with your permissions in %s.",
	), l.report, name)}
	days, to := locale.Pick("02/01/2006", "Jan 2, 2006"), locale.Pick("a", "to")
	if l.result.Period != nil {
		lines = append(lines, locale.Pick("Período:", "Period:")+" "+rangeText(l.result.Period, days, to)+".")
	}
	if l.result.Previous != nil {
		lines = append(lines, locale.Pick("Comparado com:", "Compared with:")+" "+rangeText(l.result.Previous, days, to)+".")
	}
	if truncated || total > shown {
		more := ""
		if truncated {
			more = "+"
		}
		lines = append(lines, fmt.Sprintf(locale.Pick(
			"Mostrando %d de %d%s linhas. Veja o relatório completo no %s.", "Showing %d of %d%s rows. See the full report in %s.",
		), shown, total, more, name))
	}
	return append(lines, locale.Pick(l.note[0], l.note[1]))
}

func displayed(line []cell, weight string) (cells []shownCell, text string) {
	texts := make([]string, len(line))
	for index, one := range line {
		side := "left"
		if one.value != nil {
			side = "right"
		}
		texts[index] = one.display()
		cells = append(cells, shownCell{side, weight, texts[index]})
	}
	return cells, strings.Join(texts, "\t")
}

func write(l *letter) (mail.Message, error) {
	built, locale := gridOf(l.result), mail.LocaleOf(l.recipient.locale)
	total := len(built.rows)
	shown := min(total, mostShown)
	view := letterView{
		Language: locale.Tag(), Header: l.brand.Header(), Greeting: locale.Greeting(l.recipient.name), Link: l.link, Color: l.brand.Color,
		Action: locale.Pick("Abrir relatório", "Open report"), Signature: l.brand.Signature(locale), Lines: l.lines(locale, shown, total),
		Footer: locale.Pick("Você recebe este e-mail porque foi incluído no envio programado deste relatório.",
			"You receive this email because you were added to the scheduled delivery of this report."),
		Headers: built.headers, Width: max(len(built.headers), 1),
	}
	text := []string{view.Greeting, ""}
	text = append(append(text, view.Lines...), "", strings.Join(built.headers, "\t"))
	add := func(line []cell, weight string) {
		cells, written := displayed(line, weight)
		view.Rows, text = append(view.Rows, cells), append(text, written)
	}
	for _, line := range built.rows[:shown] {
		add(line, "")
	}
	if len(l.result.Groups) > 0 {
		add(built.totals, "font-weight:bold;")
	}
	if total == 0 {
		view.Empty = locale.Pick("Nenhum registro encontrado.", "No records found.")
		text = append(text, view.Empty)
	}
	open := l.brand.Apply(locale.Pick("Abrir no {app}", "Open in {app}"))
	text = append(text, "", open+": "+l.link, "", view.Footer, "", view.Signature, "")
	var page strings.Builder
	err := letterPage.Execute(&page, view)
	return mail.Message{To: l.recipient.email, Subject: locale.Pick("Relatório:", "Report:") + " " + l.report, HTML: page.String(), Text: strings.Join(text, "\n")}, err
}
