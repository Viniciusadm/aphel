package proposals

import (
	"fmt"
	"strings"
	"time"

	"aphel/clock"
	"aphel/payload"
	"aphel/text"
)

const longestSlug = 60

type language struct {
	thousands, point     string
	date, moment         string
	yes, no              string
	title                string
	item, quantity       string
	unitPrice, discount  string
	discounts, taxes     string
	noItems, unavailable string
	page, pageOf         string
	dollar, gap          string
	statuses             map[string]string
}

var portuguese = &language{
	thousands: ".", point: ",", date: "02/01/2006", moment: "02/01/2006 15:04",
	yes: "Sim", no: "Não", title: "Proposta nº", item: "Item", quantity: "Qtd.", unitPrice: "Preço unit.", discount: "Desconto",
	discounts: "Descontos", taxes: "Impostos", noItems: "Nenhum item nesta oportunidade.", unavailable: "Itens indisponíveis.",
	page: "Página", pageOf: "de", dollar: "US$", gap: " ",
	statuses: map[string]string{"open": "Em aberto", "won": "Ganha", "lost": "Perdida"},
}

var english = &language{
	thousands: ",", point: ".", date: "01/02/2006", moment: "01/02/2006 03:04 PM",
	yes: "Yes", no: "No", title: "Proposal no.", item: "Item", quantity: "Qty.", unitPrice: "Unit price", discount: "Discount",
	discounts: "Discounts", taxes: "Taxes", noItems: "No items in this deal.", unavailable: "Items unavailable.",
	page: "Page", pageOf: "of", dollar: "$", gap: "",
	statuses: map[string]string{"open": "Open", "won": "Won", "lost": "Lost"},
}

func languageOf(locale string) *language {
	code, _, _ := strings.Cut(strings.ReplaceAll(strings.ToLower(strings.TrimSpace(locale)), "_", "-"), "-")
	if code == "en" {
		return english
	}
	return portuguese
}

func onlyDigits(written string) bool {
	return strings.Trim(written, "0123456789") == ""
}

func (l *language) decimal(written string, least, most int) string {
	written = strings.TrimSpace(written)
	unsigned, negative := strings.CutPrefix(written, "-")
	whole, fraction, _ := strings.Cut(unsigned, ".")
	if whole+fraction == "" || !onlyDigits(whole) || !onlyDigits(fraction) {
		return written
	}
	whole = strings.TrimLeft(whole, "0")
	if whole == "" {
		whole = "0"
	}
	for place := len(whole) - 3; place > 0; place -= 3 {
		whole = whole[:place] + l.thousands + whole[place:]
	}
	fraction = strings.TrimRight(fraction[:min(len(fraction), most)], "0")
	if missing := least - len(fraction); missing > 0 {
		fraction += strings.Repeat("0", missing)
	}
	if fraction != "" {
		whole += l.point + fraction
	}
	if negative {
		return "-" + whole
	}
	return whole
}

func (l *language) number(written string) string { return l.decimal(written, 0, 4) }

func (l *language) money(written, currency string) string {
	symbol, gap := strings.ToUpper(currency), " "
	switch symbol {
	case "BRL":
		symbol = "R$"
	case "USD":
		symbol, gap = l.dollar, l.gap
	case "EUR":
		symbol, gap = "€", l.gap
	case "GBP":
		symbol, gap = "£", l.gap
	}
	amount := l.decimal(written, 2, 2)
	if rest, negative := strings.CutPrefix(amount, "-"); negative {
		return "-" + symbol + gap + rest
	}
	return symbol + gap + amount
}

func (l *language) answer(yes bool) string {
	if yes {
		return l.yes
	}
	return l.no
}

func (l *language) day(written string, zone *time.Location) string {
	if day, valid := clock.ParseDay(written); valid {
		return day.Format(l.date)
	}
	if moment, err := time.Parse(time.RFC3339, written); err == nil {
		return moment.In(zone).Format(l.date)
	}
	return written
}

func (l *language) instant(written string, zone *time.Location) string {
	if moment, err := time.Parse(time.RFC3339, written); err == nil {
		return moment.In(zone).Format(l.moment)
	}
	return l.day(written, zone)
}

func (l *language) text(value any) string {
	switch known := value.(type) {
	case nil:
		return ""
	case string:
		return known
	case bool:
		return l.answer(known)
	case []any:
		var parts []string
		for _, each := range known {
			if part := l.text(each); part != "" {
				parts = append(parts, part)
			}
		}
		return strings.Join(parts, ", ")
	case map[string]any:
		for _, name := range []string{"name", "display_name", "label", "title"} {
			if known[name] != nil {
				return l.text(known[name])
			}
		}
		return ""
	}
	return plain(value)
}

func plain(value any) string {
	switch known := value.(type) {
	case nil:
		return ""
	case string:
		return known
	}
	written, err := payload.Encode(value)
	if err != nil {
		return ""
	}
	return string(written)
}

func numbered(number uint32) string { return fmt.Sprintf("%04d", number) }

func slug(written string) string {
	words := strings.FieldsFunc(text.Plain(written), func(letter rune) bool {
		return (letter < '0' || letter > '9') && (letter < 'a' || letter > 'z')
	})
	joined := strings.Join(words, "-")
	return strings.TrimRight(joined[:min(len(joined), longestSlug)], "-")
}
