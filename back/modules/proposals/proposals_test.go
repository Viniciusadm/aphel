package proposals

import (
	"strings"
	"testing"
	"time"

	"aphel/clock"
	"aphel/contracts/documents"
	"aphel/field"
	"aphel/payload"
)

func known() *catalog {
	made := &catalog{places: map[string]int{}}
	made.add(typed(dealGroup, "deal.title", "Título", field.Text), typed(dealGroup, "deal.amount", "Valor", field.Currency), typed(dealGroup, "deal.fechamento", "Fechamento", field.Date))
	made.add(commonVariables...)
	return made
}

func sampled(words *language) *facts {
	zone, _ := clock.Zone("America/Sao_Paulo")
	today, _ := clock.ParseDay("2026-03-09")
	return &facts{
		language: words, issuer: "Acme", currency: "BRL", zone: zone, today: today, template: "Modelo",
		deal: map[string]any{
			"title": "Projeto", "status": "won", "amount": 1234.5, "currency": "USD", "company_id": "x", "company": map[string]any{"display_name": "Alfa"},
			"custom_fields": map[string]any{"fechamento": "2026-04-05", "cores": []any{"azul", true}},
		},
	}
}

func TestMarkupBecomesBlocks(t *testing.T) {
	parsed := parse("# Título\r\n\nUm\n**dois** {{deal.title}}\n- a\n* b\n{{ items_table }}\n---\n{{page_break}}\n####não\n-x")
	var kinds []string
	for _, part := range parsed.blocks {
		kinds = append(kinds, string(part.kind))
	}
	if got := strings.Join(kinds, " "); got != "heading paragraph list items_table rule page_break paragraph" {
		t.Fatal(got)
	}
	bold := parsed.blocks[1].lines[1][0]
	if !bold.bold || bold.text != "dois" || len(parsed.blocks[2].lines) != 2 || len(parsed.issues) != 0 {
		t.Fatalf("%+v %v", parsed.blocks, parsed.issues)
	}
}

func TestEscapesAreText(t *testing.T) {
	line := parse(`\*\* \{\{a\}\} \\ \n`).blocks[0].lines[0]
	if len(line) != 1 || line[0].text != `** {{a}} \ \n` || line[0].bold {
		t.Fatalf("%+v", line)
	}
}

func TestProblemsTellTheirPlace(t *testing.T) {
	body := "  çã {{deal.nada}} {{}} {{Deal}}\n##   {{items_table}}\n- {{page_break}} {{deal.title\n{{todos}}"
	var told []string
	for _, problem := range parse(body).check(known()) {
		told = append(told, problem.String())
	}
	expected := []string{
		"line 1, column 6: unknown_variable {{deal.nada}}", "line 1, column 20: empty_variable", "line 1, column 25: invalid_variable {{Deal}}",
		"line 2, column 4: block_variable_inline {{items_table}}", "line 3, column 3: block_variable_inline {{page_break}}",
		"line 3, column 18: unclosed_variable", "line 4, column 1: unknown_variable {{todos}}",
	}
	if strings.Join(told, "\n") != strings.Join(expected, "\n") {
		t.Fatal(strings.Join(told, "\n"))
	}
}

func TestNumbersFollowTheLanguage(t *testing.T) {
	cases := map[string]string{
		portuguese.money("1234567.899", "brl"): "R$ 1.234.567,89", portuguese.money("-5", "USD"): "-US$ 5,00", english.money("1234.5", "USD"): "$1,234.50",
		english.money("1", "BRL"): "R$ 1.00", english.money("-1", "EUR"): "-€1.00", portuguese.money("x", "CHF"): "CHF x", portuguese.number("0010.50000"): "10,5",
		portuguese.number(".5"): "0,5", portuguese.decimal("12.00", 0, 2): "12", english.number("1000"): "1,000", portuguese.number(""): "",
		portuguese.day("2026-01-02", time.UTC): "02/01/2026", english.day("2026-01-02T10:00:00Z", time.UTC): "01/02/2026", english.day("ontem", time.UTC): "ontem",
		english.instant("2026-01-02T15:04:05Z", time.UTC): "01/02/2026 03:04 PM", portuguese.instant("2026-01-02", time.UTC): "02/01/2026",
		slug("  Ação & Reação — 2ª fase! "): "acao-reacao-2-fase", slug(strings.Repeat("ab ", 40)): strings.TrimSuffix(strings.Repeat("ab-", 20), "-"), slug("—"): "",
	}
	for got, expected := range cases {
		if got != expected {
			t.Errorf("%q, expected %q", got, expected)
		}
	}
	for tag, expected := range map[string]*language{"en": english, "EN_us": english, "en-GB": english, "pt-BR": portuguese, "enx": portuguese, "": portuguese} {
		if languageOf(tag) != expected {
			t.Error(tag)
		}
	}
}

func TestVariablesOfTheDeal(t *testing.T) {
	data := sampled(portuguese)
	for path, expected := range map[string]string{
		"deal.title": "Projeto", "deal.status": "Ganha", "deal.amount": "US$ 1.234,50", "deal.company_id": "Alfa", "deal.fechamento": "05/04/2026", "deal.cores": "azul, Sim",
		"deal.nada": "", "contact.name": "", "items.total": "", "quote.total": "", "today": "09/03/2026", "organization.name": "Acme", "user.name": "",
		"proposal.number": "[proposal.number]", "proposal.template": "Modelo",
	} {
		if got := data.resolve(path, known()); got != expected {
			t.Errorf("%s: %q, expected %q", path, got, expected)
		}
	}
	data.sample, data.serial = true, 12
	if data.resolve("deal.title", known()) != "[deal.title]" || data.resolve("proposal.number", known()) != "0012" {
		t.Error("a sample shows placeholders")
	}
}

func TestTheTableOfAQuote(t *testing.T) {
	data := sampled(portuguese)
	data.quote = map[string]any{
		"currency": "BRL", "subtotal": "100.00", "discount_total": "10.00", "total": "99.50", "valid_until": "2026-05-01", "number": int64(7),
		"items": []any{map[string]any{"name": "Plano", "unit": "mês", "quantity": "2.0000", "unit_price": "50", "discount_type": "percent", "discount_value": "10.00", "discount_amount": "10", "total": "90"}},
	}
	data.offer = quoted(data.quote)
	shown := data.table()
	row := shown.Rows[0]
	if row != (tableRow{"Plano (mês)", "2", "R$ 50,00", "10%", "R$ 90,00"}) || shown.Tax != "R$ 9,50" || !shown.Available {
		t.Fatalf("%+v", shown)
	}
	if data.resolve("quote.valid_until", known()) != "01/05/2026" || data.resolve("quote.number", known()) != "7" || data.resolve("items.count", known()) != "1" {
		t.Error("the quote fills its variables")
	}
	data.offer = nil
	if missing := data.printedTable(data.table()); *missing.Empty != "Itens indisponíveis." || len(missing.Rows) != 0 {
		t.Errorf("%+v", missing)
	}
}

func TestBlocksKeepOnlyTheirOwnMembers(t *testing.T) {
	data := sampled(english)
	written, err := payload.Encode(data.render(parse("# {{X}}\n---\ntexto"), known()))
	expected := `[{"type":"heading","level":1,"spans":[]},{"type":"rule"},{"type":"paragraph","lines":[[{"text":"texto","bold":false,"variable":null}]]}]`
	if err != nil || string(written) != expected {
		t.Fatalf("%s %v", written, err)
	}
	if documents.BlockKind("rule") != documents.Rule {
		t.Fatal("the kinds are those of documents")
	}
}

func TestTemplatesAreChecked(t *testing.T) {
	long := strings.Repeat("d", longestDescription+1)
	wrong := &template{Key: "1a", Name: " ", Description: &long, Body: "\n", Default: true}
	var names []string
	for _, problem := range wrong.problems() {
		names = append(names, problem.Field)
	}
	if strings.Join(names, " ") != "key name description body is_default" {
		t.Fatal(names)
	}
	if found := (&template{Key: "modelo__2", Name: "Modelo", Body: "Olá", Active: true, Default: true}).problems(); len(found) != 0 {
		t.Fatal(found)
	}
}

func TestPackagesAreReadLeniently(t *testing.T) {
	made := proposed(map[string]any{"key": " a ", "name": " A ", "description": "  ", "is_default": "sim"})
	if made.Key != "a" || made.Name != "A" || made.Description != nil || !made.Active || made.Default {
		t.Fatalf("%+v", made)
	}
	if _, valid := listOf(map[string]any{"templates": map[string]any{}}); valid {
		t.Fatal("templates must be a list")
	}
}
