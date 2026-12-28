package proposals

import (
	"context"

	"aphel/contracts/crm"
	"aphel/field"
	"aphel/fields"
	"aphel/module"
)

const (
	dealGroup    = "deal"
	contactGroup = "contact"
	companyGroup = "company"
	quoteGroup   = "quote"
	itemsGroup   = "items"
	todayPath    = "today"
)

type variable struct {
	Key   string      `json:"key"`
	Label string      `json:"label"`
	Group string      `json:"group"`
	Type  *field.Type `json:"field_type"`
	Block bool        `json:"block"`
}

type catalog struct {
	entries []variable
	places  map[string]int
}

func (c *catalog) has(path string) bool {
	_, known := c.places[path]
	return known
}

func (c *catalog) typeOf(path string) field.Type {
	if place, known := c.places[path]; known && c.entries[place].Type != nil {
		return *c.entries[place].Type
	}
	return ""
}

func (c *catalog) add(entries ...variable) {
	for _, entry := range entries {
		if !c.has(entry.Key) {
			c.places[entry.Key] = len(c.entries)
			c.entries = append(c.entries, entry)
		}
	}
}

func typed(group, key, label string, kind field.Type) variable {
	return variable{Key: key, Label: label, Group: group, Type: &kind}
}

func (c *catalog) addFields(ctx context.Context, group, kind string) error {
	entity, enabled, err := module.EnabledEntity(ctx, kind)
	if err != nil || !enabled {
		return err
	}
	set, err := fields.Visible(ctx, entity)
	if tolerated(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for index := range set.Fields {
		if known := &set.Fields[index]; known.Usable() {
			c.add(typed(group, group+"."+known.Key, known.Label, known.Type))
		}
	}
	return nil
}

func variables(ctx context.Context) (*catalog, error) {
	known := &catalog{places: map[string]int{}}
	known.add(typed(dealGroup, "deal.title", "Título", field.Text), typed(dealGroup, "deal.amount", "Valor", field.Currency))
	if err := known.addFields(ctx, dealGroup, crm.Deal); err != nil {
		return nil, err
	}
	known.add(typed(contactGroup, "contact.name", "Nome", field.Text))
	if err := known.addFields(ctx, contactGroup, crm.Contact); err != nil {
		return nil, err
	}
	known.add(typed(companyGroup, "company.name", "Nome", field.Text))
	if err := known.addFields(ctx, companyGroup, crm.Company); err != nil {
		return nil, err
	}
	known.add(commonVariables...)
	return known, nil
}

var commonVariables = []variable{
	{Group: "owner", Key: "owner.name", Label: "Responsável pela oportunidade"},
	{Group: "user", Key: "user.name", Label: "Quem gerou a proposta"},
	{Group: "user", Key: "user.email", Label: "E-mail de quem gerou"},
	{Group: "organization", Key: "organization.name", Label: "Nome da organização"},
	{Group: "proposal", Key: "proposal.number", Label: "Número da proposta"},
	{Group: "proposal", Key: "proposal.template", Label: "Nome do modelo"},
	typed("proposal", todayPath, "Data de hoje", field.Date),
	{Group: itemsGroup, Key: "items.count", Label: "Quantidade de itens"},
	{Group: itemsGroup, Key: "items.subtotal", Label: "Subtotal dos itens"},
	{Group: itemsGroup, Key: "items.discount_total", Label: "Total de descontos"},
	{Group: itemsGroup, Key: "items.total", Label: "Total geral dos itens"},
	{Group: quoteGroup, Key: "quote.number", Label: "Número da cotação"},
	{Group: quoteGroup, Key: "quote.version", Label: "Versão da cotação"},
	typed(quoteGroup, "quote.title", "Título da cotação", field.Text),
	typed(quoteGroup, "quote.valid_until", "Validade da cotação", field.Date),
	typed(quoteGroup, "quote.terms", "Condições da cotação", field.LongText),
	typed(quoteGroup, "quote.notes", "Observações da cotação", field.LongText),
	{Group: quoteGroup, Key: "quote.subtotal", Label: "Subtotal da cotação"},
	{Group: quoteGroup, Key: "quote.discount_total", Label: "Descontos da cotação"},
	{Group: quoteGroup, Key: "quote.tax_total", Label: "Impostos da cotação"},
	{Group: quoteGroup, Key: "quote.total", Label: "Total da cotação"},
	{Group: quoteGroup, Key: "quote.public_url", Label: "Link público da cotação"},
	{Group: "blocks", Key: string(itemsTable), Label: "Tabela de itens", Block: true},
	{Group: "blocks", Key: string(pageBreak), Label: "Quebra de página", Block: true},
}
