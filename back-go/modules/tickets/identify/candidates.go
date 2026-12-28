package identify

import (
	"context"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/contracts/party"
	"aphel/module"
	"aphel/modules/tickets/desk"
	"aphel/modules/tickets/parties"
	directory "aphel/party"
	"aphel/query"
	"aphel/text"
)

const (
	usualSearch     = 3
	askedSearch     = 5
	mostCandidates  = 15
	shortAnswer     = 4
	shortestTerm    = 3
	longestTerm     = 80
	domainFieldName = "domain"
)

type candidates struct {
	contacts    []string
	companies   []string
	byCompanies bool
}

func add(known []string, found ...string) []string {
	for _, id := range found {
		if !slices.Contains(known, id) && len(known) < mostCandidates {
			known = append(known, id)
		}
	}
	return known
}

func emailDomain(sender string) string {
	at := strings.LastIndex(sender, "@")
	if at < 0 {
		return ""
	}
	domain := strings.ToLower(strings.TrimSpace(sender[at+1:]))
	if !strings.Contains(domain, ".") || party.PersonalDomain(domain) {
		return ""
	}
	return domain
}

func domainLabel(domain string) string {
	label, _, _ := strings.Cut(domain, ".")
	if label = strings.TrimSpace(label); utf8.RuneCountInString(label) < shortestTerm {
		return ""
	}
	return label
}

func cnpjsIn(message string) []string {
	var found []string
	var digits strings.Builder
	for _, letter := range message + " " {
		switch {
		case letter >= '0' && letter <= '9':
			digits.WriteRune(letter)
		case strings.ContainsRune("./-", letter) && digits.Len() > 0:
		default:
			if digits.Len() == cnpjDigits {
				if document := directory.NormalizeIdentifier(party.CNPJ, digits.String()); document != "" {
					found = append(found, document)
				}
			}
			digits.Reset()
		}
	}
	slices.Sort(found)
	return slices.Compact(found)
}

func termOf(written string) string {
	term := text.Cut(strings.TrimFunc(strings.TrimSpace(written), func(letter rune) bool { return !unicode.IsLetter(letter) && !unicode.IsNumber(letter) }), longestTerm)
	if utf8.RuneCountInString(term) < shortestTerm {
		return ""
	}
	return term
}

func search(ctx context.Context, kind string, wanted *query.Query) ([]string, error) {
	entity, enabled, err := module.EnabledEntity(ctx, kind)
	if err != nil || !enabled {
		return nil, err
	}
	found, _, err := query.List(ctx, entity, wanted)
	return found, err
}

func matching(ctx context.Context, lookup directory.Lookup, kind string) ([]string, error) {
	lookup.Types = []string{kind}
	found, err := directory.Find(ctx, lookup)
	ids := make([]string, len(found))
	for index, match := range found {
		ids[index] = match.Record.ID
	}
	return ids, err
}

func (c *candidates) byDomain(ctx context.Context, domain string, limit int) error {
	found, err := search(ctx, crm.Company, &query.Query{Filter: query.Where(domainFieldName, query.Eq, domain), Limit: limit})
	c.companies = add(c.companies, found...)
	return err
}

func (c *candidates) byDocuments(ctx context.Context, documents []string) error {
	if !c.byCompanies || len(documents) == 0 {
		return nil
	}
	found, err := matching(ctx, directory.Lookup{Scheme: party.CNPJ, Values: documents}, crm.Company)
	c.companies = add(c.companies, found...)
	return err
}

func (c *candidates) bySender(ctx context.Context, sender string) error {
	if sender == "" {
		return nil
	}
	lookup := directory.Lookup{Kind: party.Phone, Values: []string{sender}}
	if strings.Contains(sender, "@") {
		lookup.Kind = party.Email
	}
	found, err := matching(ctx, lookup, crm.Contact)
	if err != nil {
		return err
	}
	c.contacts = add(c.contacts, found...)
	if !c.byCompanies {
		return nil
	}
	if found, err = matching(ctx, lookup, crm.Company); err != nil {
		return err
	}
	c.companies = add(c.companies, found...)
	if domain := emailDomain(sender); domain != "" {
		return c.byDomain(ctx, domain, usualSearch)
	}
	return nil
}

func candidatesFor(ctx context.Context, about *subject, answers []string, allowed *creation) (*candidates, error) {
	found := &candidates{byCompanies: allowed.companies}
	if id, valid := clock.ParseID(desk.Text(about.contact, "id")); valid {
		found.contacts = add(found.contacts, id)
	}
	sender := strings.TrimSpace(about.sender)
	if err := found.bySender(ctx, sender); err != nil {
		return nil, err
	}
	if err := found.byDocuments(ctx, cnpjsIn(about.message+"\n"+strings.Join(answers, "\n"))); err != nil {
		return nil, err
	}
	if found.byCompanies {
		named, err := new(parties.Registered).Mentioned(ctx, about.title+"\n"+about.message)
		if err != nil {
			return nil, err
		}
		for _, company := range named {
			found.companies = add(found.companies, company.ID)
		}
	}
	terms := []string{about.senderName, domainLabel(emailDomain(sender))}
	for _, answer := range answers {
		if len(strings.Fields(answer)) <= shortAnswer {
			terms = append(terms, answer)
		}
	}
	return found, found.lookUp(ctx, terms, usualSearch)
}

func (c *candidates) lookUp(ctx context.Context, terms []string, limit int) error {
	for _, written := range terms {
		term := termOf(written)
		if term == "" {
			continue
		}
		if documents := cnpjsIn(term); c.byCompanies && len(documents) > 0 {
			if err := c.byDocuments(ctx, documents); err != nil {
				return err
			}
			continue
		}
		if err := c.byTerm(ctx, term, limit); err != nil {
			return err
		}
	}
	return nil
}

func (c *candidates) byTerm(ctx context.Context, term string, limit int) error {
	found, err := search(ctx, crm.Contact, &query.Query{Search: term, Limit: limit})
	if err != nil {
		return err
	}
	c.contacts = add(c.contacts, found...)
	if !c.byCompanies {
		return nil
	}
	if found, err = search(ctx, crm.Company, &query.Query{Search: term, Limit: limit}); err != nil {
		return err
	}
	c.companies = add(c.companies, found...)
	if domain := directory.NormalizeDomain(term); strings.Contains(term, ".") && domain != "" {
		return c.byDomain(ctx, domain, limit)
	}
	return nil
}
