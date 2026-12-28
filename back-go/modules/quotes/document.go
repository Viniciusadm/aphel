package quotes

import (
	"context"
	"fmt"
	"strings"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/contracts/documents"
	"aphel/fields"
	"aphel/organization"

	"github.com/shopspring/decimal"
)

const (
	hiddenValue = "—"
	longestSlug = 60
	pdf         = "application/pdf"
)

func grouped(value decimal.Decimal, least, most int32) string {
	written := value.RoundBank(most).StringFixed(most)
	sign := ""
	if rest, negative := strings.CutPrefix(written, "-"); negative {
		sign, written = "-", rest
	}
	integer, fraction, _ := strings.Cut(written, ".")
	for len(fraction) > int(least) && strings.HasSuffix(fraction, "0") {
		fraction = fraction[:len(fraction)-1]
	}
	for place := len(integer) - 3; place > 0; place -= 3 {
		integer = integer[:place] + "." + integer[place:]
	}
	if fraction != "" {
		integer += "," + fraction
	}
	return sign + integer
}

func priced(value decimal.Decimal, currency string) string {
	symbol := strings.ToUpper(currency)
	if known := map[string]string{"BRL": "R$", "USD": "US$", "EUR": "€", "GBP": "£"}[symbol]; known != "" {
		symbol = known
	}
	written := grouped(value, 2, 2)
	if rest, negative := strings.CutPrefix(written, "-"); negative {
		return "-" + symbol + " " + rest
	}
	return symbol + " " + written
}

func fileName(q *quote) string {
	var slug strings.Builder
	for _, letter := range q.Title {
		switch {
		case letter >= '0' && letter <= '9', letter >= 'a' && letter <= 'z', letter >= 'A' && letter <= 'Z':
			slug.WriteString(strings.ToLower(string(letter)))
		case slug.Len() > 0 && !strings.HasSuffix(slug.String(), "-"):
			slug.WriteByte('-')
		}
	}
	name := fmt.Sprintf("cotacao-%d-v%d", q.Number, q.Version)
	if title := strings.TrimRight(slug.String(), "-"); title != "" {
		name += "-" + title[:min(len(title), longestSlug)]
	}
	return name + ".pdf"
}

type sheet struct {
	*quote
	profile *organization.Profile
	rows    []item
	around  people
	policy  *fields.Policy
	english bool
	blocks  []documents.Block
}

func (s *sheet) pick(portuguese, english string) string {
	if s.english {
		return english
	}
	return portuguese
}

func (s *sheet) shows(key string) bool { return s.policy.Key(key) != fields.Hidden }

func (s *sheet) money(key string, value decimal.Decimal) string {
	if !s.shows(key) {
		return hiddenValue
	}
	return priced(value, s.Currency)
}

func (s *sheet) field(label, value string) {
	if strings.TrimSpace(value) != "" {
		s.blocks = append(s.blocks, documents.Block{Kind: documents.Field, Label: label, Value: value})
	}
}

func (s *sheet) heading(text string) {
	s.blocks = append(s.blocks, documents.Block{Kind: documents.Heading, Level: 3, Spans: []documents.Span{{Text: text, Bold: true}}})
}

func (s *sheet) section(title string, content *string) {
	if chosen(content) == "" {
		return
	}
	s.heading(title)
	block := documents.Block{Kind: documents.Paragraph}
	for line := range strings.SplitSeq(strings.TrimSuffix(*content, "\n"), "\n") {
		block.Lines = append(block.Lines, []documents.Span{{Text: strings.TrimSuffix(line, "\r")}})
	}
	s.blocks = append(s.blocks, block)
}

func (s *sheet) write() {
	s.heading(s.Title)
	s.field(s.pick("Situação", "Status"), labelOf(s.Status).In(s.pick("pt-BR", "en")))
	s.field(s.pick("Empresa", "Company"), chosen(s.around.company))
	s.field(s.pick("Contato", "Contact"), chosen(s.around.contact))
	if owner := s.around.owner; owner != nil {
		s.field(s.pick("Responsável", "Owner"), owner.name+" <"+owner.email+">")
	}
	if s.ValidUntil != nil {
		s.field(s.pick("Válida até", "Valid until"), s.ValidUntil.Format("02/01/2006"))
	}
	if s.AcceptedName != nil {
		when := ""
		if s.AcceptedAt != nil {
			when = s.AcceptedAt.In(zoneOf(s.profile)).Format("02/01/2006 15:04")
		}
		s.field(s.pick("Aceita por", "Accepted by"), strings.TrimSpace(*s.AcceptedName+" "+when))
	}
	s.blocks = append(s.blocks, documents.Block{Kind: documents.Gap}, documents.Block{Kind: documents.TableKind, Table: s.table()})
	s.section(s.pick("Condições", "Terms"), s.Terms)
	s.section(s.pick("Observações", "Notes"), s.Notes)
}

func (s *sheet) table() *documents.Table {
	table := &documents.Table{
		Columns: []documents.Column{
			{Label: "Item", Weight: 203.28},
			{Label: s.pick("Qtd.", "Qty."), Weight: 44, RightAligned: true},
			{Label: s.pick("Preço unit.", "Unit price"), Weight: 82, RightAligned: true},
			{Label: s.pick("Desconto", "Discount"), Weight: 68, RightAligned: true},
			{Label: "Total", Weight: 86, RightAligned: true},
		},
		Rows: make([][]string, len(s.rows)),
		Summary: []documents.Summary{
			{Label: "Subtotal", Value: s.money(subtotalField, s.Subtotal)},
			{Label: s.pick("Descontos", "Discounts"), Value: s.money(discountField, s.DiscountTotal)},
			{Label: s.pick("Impostos", "Taxes"), Value: s.money(taxField, s.TaxTotal)},
			{Label: "Total", Value: s.money(totalField, s.Total), Bold: true},
		},
	}
	for index := range s.rows {
		row := &s.rows[index]
		name, discount := row.Name, hiddenValue
		if chosen(row.Unit) != "" {
			name += " (" + *row.Unit + ")"
		}
		if about := chosen(row.Description); about != "" {
			name += " — " + about
		}
		if !row.Discount.IsZero() {
			discount = priced(row.Discount, s.Currency)
		}
		table.Rows[index] = []string{name, grouped(row.Quantity, 0, 4), priced(row.UnitPrice, s.Currency), discount, s.money(totalField, row.Total)}
	}
	return table
}

func printed(ctx context.Context, id string) (*documents.File, error) {
	known, err := find(ctx, crm.ReadQuotes, id)
	if err != nil {
		return nil, err
	}
	s := &sheet{quote: known}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if s.policy, err = fields.PolicyFor(ctx, scope, entity); err != nil {
		return nil, err
	}
	if s.profile, err = organization.Find(ctx); err != nil {
		return nil, err
	}
	if s.rows, err = readItems(ctx, known.ID); err != nil {
		return nil, err
	}
	if s.around, err = known.people(ctx); err != nil {
		return nil, err
	}
	s.english = strings.HasPrefix(s.profile.Locale, "en")
	s.write()
	content, err := documents.Render(ctx, &documents.Document{
		Header: documents.Header{
			Issuer: s.profile.Name, Title: fmt.Sprintf("%s %d (v%d)", s.pick("Cotação nº", "Quote no."), known.Number, known.Version),
			Subtitle: clock.Now().In(zoneOf(s.profile)).Format("02/01/2006"), PageLabel: s.pick("Página", "Page"), PageOfLabel: s.pick("de", "of"),
		},
		Blocks: s.blocks,
	})
	return &documents.File{Name: fileName(known), Type: pdf, Content: content}, err
}

var source = &documents.Source{Type: kind, Load: printed}
