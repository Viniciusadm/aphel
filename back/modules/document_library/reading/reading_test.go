package reading

import (
	"strings"
	"testing"
	"time"

	"aphel/clock"
)

func pointer[T any](value T) *T { return &value }

func dayOf(year int, month time.Month, day int) *clock.Day {
	return &clock.Day{Time: time.Date(year, month, day, 0, 0, 0, 0, time.UTC)}
}

func sameDay(left, right *clock.Day) bool {
	if left == nil || right == nil {
		return left == right
	}
	return left.Equal(right.Time)
}

func brazilian() *Vocabulary {
	return &Vocabulary{
		Months:   []string{"janeiro", "fevereiro", "marco"},
		LongDate: pointer(`(\d{1,2}) de ([a-z]+) de (\d{4})`),
		Schemes:  []Scheme{{"cnpj", 14}, {"cpf", 11}},
		Identifiers: []IdentifierRule{
			{Pattern: `(\d{2})\.(\d{3})\.(\d{3})/(\d{4})-(\d{2})`, Mask: "cnpj"},
			{Pattern: `raiz (\d{8})`, Mask: "cnpj", Append: "0001", Complete: true, ByRoot: true},
		},
		FileName: &FileNameRule{Pattern: `[_ -]([0-9]{11,14})$`, MinDigits: 11},
	}
}

func TestCompileReadsClassesOfUnicode(t *testing.T) {
	for pattern, text := range map[string]string{
		`^\w+$`: "ação", `^[\w ]+$`: "não há", `^\s$`: "\u00a0", `^\d+$`: "١٢", `emissão`: "EMISSÃO", `^[]a]+$`: "]a", `^\S\W$`: "ç-", `^\\d$`: `\d`,
	} {
		compiled, err := Compile(pattern)
		if err != nil || !compiled.MatchString(text) {
			t.Errorf("%s does not find %q: %v", pattern, text, err)
		}
	}
	if _, err := Compile("(a"); err == nil {
		t.Error("an open group was accepted")
	}
}

func TestRulesChooseTheKind(t *testing.T) {
	read := NewText("CERTIDÃO NEGATIVA\nReceita Federal\nválida")
	kinds := []Kind{
		{Key: "off", Rules: []Rule{{Scope: Anywhere, Text: "certidao", Required: true}}},
		{Key: "none", Active: true},
		{Key: "second_line", Active: true, Rules: []Rule{{Scope: Line, Line: pointer(uint32(2)), Text: "certidao", Required: true}}},
		{Key: "right", Active: true, Rules: []Rule{{Scope: Line, Line: pointer(uint32(2)), Text: "receita federal", Required: true}, {Scope: Anywhere, Text: "Valida", Required: true}}},
	}
	if found := Match(kinds, read); found == nil || found.Key != "right" {
		t.Fatalf("%+v", found)
	}
	if found := Match(kinds[:3], read); found != nil {
		t.Fatalf("%+v", found)
	}
}

func TestDatesAndPeriods(t *testing.T) {
	known := brazilian()
	for written, expected := range map[string]*clock.Day{
		"05/03/2026": dayOf(2026, 3, 5), "5.3.2026": dayOf(2026, 3, 5), "2026-03-05": dayOf(2026, 3, 5), "5 de Março de 2026": dayOf(2026, 3, 5),
		"31/02/2026": nil, "5 de smarch de 2026": nil, "": nil,
	} {
		if found := known.date(written); !sameDay(found, expected) {
			t.Errorf("date %q: %v", written, found)
		}
	}
	for written, expected := range map[string]*clock.Day{
		"03/2026": dayOf(2026, 3, 1), "Fevereiro/2026": dayOf(2026, 2, 1), "15/03/2026": dayOf(2026, 3, 1), "13/2026": nil, "2026": nil, "1": nil,
	} {
		if found := known.period(written); !sameDay(found, expected) {
			t.Errorf("period %q: %v", written, found)
		}
	}
}

func TestExtractionExpiresByTheDaysOfTheKind(t *testing.T) {
	kind := &Kind{Validity: FixedDays, ValidityDays: pointer(uint32(30)), Extraction: Extraction{Year: []string{`ano (\d{4})`}, Identifier: []string{`parcela (\d+)`}}}
	found := brazilian().Extract(kind, NewText("Emitida em 05/03/2026, ano 2025, parcela 7"))
	if !sameDay(found.IssuedOn, dayOf(2026, 3, 5)) || !sameDay(found.ExpiresOn, dayOf(2026, 4, 4)) || *found.Year != 2025 || *found.Identifier != "7" || found.Period != nil {
		t.Fatalf("%+v", found)
	}
	kind.Validity = None
	if found := brazilian().Extract(kind, NewText("Documento sem validade, emitido em 05/03/2026")); found.ExpiresOn != nil {
		t.Fatalf("%+v", found)
	}
}

func TestFileNamesNeedTheirValues(t *testing.T) {
	full := Detected{IssuedOn: dayOf(2026, 3, 5), Period: dayOf(2026, 2, 1), Identifier: pointer("7")}
	for pattern, expected := range map[string]string{
		"CND_{DDMMAA}": "CND_050326", "DAS_{MMAAAA}": "DAS_022026", "IR_{AAAA}": "IR_2026", "ALT_{XX}": "ALT_07", "TAL_{TAL}": "TAL_7", "FIXO": "FIXO",
	} {
		if name, complete := (&Kind{NamePattern: pattern}).FileName(&full); !complete || name != expected {
			t.Errorf("%s: %q %v", pattern, name, complete)
		}
	}
	if _, complete := (&Kind{NamePattern: "DAS_{MMAAAA}"}).FileName(&Detected{IssuedOn: dayOf(2026, 3, 5)}); complete {
		t.Error("a name without its period was complete")
	}
}

func TestNamesOfFilesTellTheKindAndTheOwner(t *testing.T) {
	kinds := []Kind{{Key: "cnd", Active: true}, {Key: "cnd_federal", Active: true}, {Key: "das", Active: true}}
	for file, expected := range map[string]Named{
		"CND_FEDERAL_12345678000195.pdf": {&kinds[1], "", "12345678000195"},
		"das_022026_12345678000195.PDF":  {&kinds[2], "022026", "12345678000195"},
		"cnd_estadual.pdf":               {&kinds[0], "estadual", ""},
	} {
		if found := brazilian().FromName(kinds, file); found == nil || *found != expected {
			t.Errorf("%s: %+v", file, found)
		}
	}
	if found := brazilian().FromName(kinds, "contrato.pdf"); found != nil {
		t.Errorf("%+v", found)
	}
	today := *dayOf(2026, 3, 5)
	monthly := brazilian().FromExtra(&kinds[2], "022026", today)
	yearly := brazilian().FromExtra(&kinds[2], "2025", today)
	if !sameDay(monthly.Period, dayOf(2026, 2, 1)) || *yearly.Year != 2025 || *brazilian().FromExtra(&kinds[2], "abc", today).Identifier != "abc" {
		t.Errorf("%+v %+v", monthly, yearly)
	}
}

func TestExtensionsAreKept(t *testing.T) {
	for given, expected := range map[[2]string]string{
		{"CND", "a.PDF"}: "CND.pdf", {"CND.xml", "a.pdf"}: "CND.xml", {"CND", "a"}: "CND", {"CND", "a.longest"}: "CND",
	} {
		if named := WithExtension(given[0], given[1]); named != expected {
			t.Errorf("%v: %q", given, named)
		}
	}
}

func TestIdentifiersAreFoundOnceAndByRootWhenAsked(t *testing.T) {
	known := brazilian()
	written := "CNPJ 11.222.333/0001-81 e 11.222.333/0001-81, invalido 11.222.333/0001-82, raiz 11222333"
	if found := known.Identify(written, false); len(found) != 1 || found[0] != "11222333000181" {
		t.Fatalf("%v", found)
	}
	if found := known.Identify("raiz 11222333", true); len(found) != 1 || found[0] != "11222333000181" {
		t.Fatalf("%v", found)
	}
	if known.SchemeOf("11222333000181") != "cnpj" || known.SchemeOf("1") != "" {
		t.Fatal("schemes")
	}
}

func TestChecksNameEveryField(t *testing.T) {
	written := &Written{Key: "Bad Key", WarnDays: 400, Validity: FixedDays, Versioning: "x", RecordTypes: []string{"a.b"}, Rules: []Rule{{Scope: Line, Text: " "}}, Extraction: &Extraction{Issued: []string{"(a"}}}
	var fields []string
	for _, problem := range written.Check(func(string) bool { return false }) {
		fields = append(fields, problem.Field)
	}
	expected := "warn_days key name group_name record_types.0 name_pattern validity_days versioning rules.0.text rules.0.line extraction.issued.0"
	if strings.Join(fields, " ") != expected {
		t.Fatalf("%v", fields)
	}
}

func TestOwnerRulesReadTheirGroup(t *testing.T) {
	named, first := OwnerRule{Pattern: `(x)?/(?<value>\d+) `}, OwnerRule{Pattern: `clientes/(\d+)`}
	if named.Value("/77 Alfa") != "77" || first.Value("Clientes/42/a.pdf") != "42" || first.Value("outros") != "" {
		t.Fatal("wrong value")
	}
	problems := CheckOwnerRules([]OwnerRule{{Pattern: `\d+`, RecordType: "a.b"}}, func(string) bool { return true })
	if len(problems) != 2 || problems[0].Field != "rules.0.pattern" || problems[1].Field != "rules.0.field" {
		t.Fatalf("%+v", problems)
	}
}
