package identify

import (
	"context"
	"slices"
	"strings"

	"aphel/contracts/crm"
	"aphel/contracts/party"
	"aphel/module"
	"aphel/modules/tickets/desk"
	directory "aphel/party"
	"aphel/record"
	"aphel/records"
	"aphel/text"
)

const (
	existing = "existing"
	brandNew = "new"
	none     = "none"

	cnpjDigits = 14
	mostOthers = 8
)

type contactDraft struct {
	ID        string `json:"existing_id,default"`
	Name      string `json:"existing_name,default"`
	FirstName string `json:"first_name,default"`
	LastName  string `json:"last_name,default"`
	Email     string `json:"email,default"`
	Phone     string `json:"phone,default"`
}

type companyDraft struct {
	Mode   string `json:"mode,default"`
	ID     string `json:"existing_id,default"`
	Known  string `json:"existing_name,default"`
	Name   string `json:"name,default"`
	Domain string `json:"domain,default"`
	CNPJ   string `json:"cnpj,default"`
	Phone  string `json:"phone,default"`
}

type company struct {
	ID   string `json:"id"`
	Name string `json:"name,default"`
}

type proposal struct {
	Contact contactDraft `json:"contact,default"`
	Company companyDraft `json:"company,default"`
	Others  []company    `json:"other_companies,default"`
}

type creation struct {
	companies       bool
	companiesKeptBy string
	contactsKeptBy  string
}

func creationOf(ctx context.Context) (*creation, error) {
	_, enabled, err := module.EnabledEntity(ctx, crm.Company)
	if err != nil {
		return nil, err
	}
	allowed := &creation{companies: enabled}
	if enabled {
		if allowed.companiesKeptBy, err = records.CreationReservedBy(ctx, crm.Company); err != nil {
			return nil, err
		}
	}
	allowed.contactsKeptBy, err = records.CreationReservedBy(ctx, crm.Contact)
	return allowed, err
}

func (c *creation) newCompanies() bool { return c.companies && c.companiesKeptBy == "" }

func find(ctx context.Context, kind, id string) (record.Values, error) {
	return desk.Load(ctx, kind, desk.ID(record.Values{"id": id}, "id"))
}

func fullName(contact record.Values) string {
	return strings.TrimSpace(desk.Text(contact, "first_name") + " " + desk.Text(contact, "last_name"))
}

func (c *contactDraft) complete(about *subject) {
	c.ID, c.Name = "", ""
	sender := strings.TrimSpace(about.sender)
	address := strings.Contains(sender, "@")
	switch {
	case address && strings.TrimSpace(c.Email) == "":
		c.Email = strings.ToLower(sender)
	case sender != "" && !address && strings.TrimSpace(c.Phone) == "":
		c.Phone = sender
	}
	if strings.TrimSpace(c.FirstName) != "" {
		return
	}
	names := strings.Fields(about.senderName)
	c.FirstName = ""
	if len(names) > 0 {
		c.FirstName, names = names[0], names[1:]
	}
	if strings.TrimSpace(c.LastName) == "" {
		c.LastName = strings.Join(names, " ")
	}
}

func (p *proposal) settle(ctx context.Context, about *subject, allowed *creation) (record.Values, error) {
	contact, err := find(ctx, crm.Contact, p.Contact.ID)
	if err != nil {
		return nil, err
	}
	if contact != nil {
		p.Contact.ID, p.Contact.Name = desk.Text(contact, "id"), fullName(contact)
	} else {
		p.Contact.complete(about)
	}
	if !allowed.companies {
		p.Company = companyDraft{Mode: none}
	} else if err := p.Company.settle(ctx, desk.Text(contact, "company_id"), allowed); err != nil {
		return nil, err
	}
	return contact, p.settleOthers(ctx, allowed)
}

func (c *companyDraft) settle(ctx context.Context, current string, allowed *creation) error {
	if c.Mode != brandNew && strings.TrimSpace(c.ID) == "" && current != "" {
		c.Mode, c.ID = existing, current
	}
	if c.Mode == existing || strings.TrimSpace(c.ID) != "" {
		found, err := find(ctx, crm.Company, c.ID)
		if err != nil {
			return err
		}
		if found != nil {
			*c = companyDraft{Mode: existing, ID: desk.Text(found, "id"), Known: desk.Text(found, "name")}
			return nil
		}
		c.ID, c.Known, c.Mode = "", "", brandNew
	}
	if c.Mode != brandNew || strings.TrimSpace(c.Name) == "" || !allowed.newCompanies() {
		*c = companyDraft{Mode: none}
		return nil
	}
	if c.CNPJ = directory.NormalizeIdentifier(party.CNPJ, c.CNPJ); len(text.Digits(c.CNPJ)) != cnpjDigits {
		c.CNPJ = ""
	}
	if c.Domain = directory.NormalizeDomain(c.Domain); party.PersonalDomain(c.Domain) {
		c.Domain = ""
	}
	return nil
}

func (p *proposal) settleOthers(ctx context.Context, allowed *creation) error {
	asked := p.Others
	p.Others = []company{}
	if !allowed.companies || p.Company.Mode == none {
		return nil
	}
	for _, other := range asked[:min(len(asked), mostOthers)] {
		found, err := find(ctx, crm.Company, other.ID)
		if err != nil {
			return err
		}
		id := desk.Text(found, "id")
		if found == nil || id == p.Company.ID || slices.ContainsFunc(p.Others, func(known company) bool { return known.ID == id }) {
			continue
		}
		p.Others = append(p.Others, company{id, desk.Text(found, "name")})
	}
	return nil
}
