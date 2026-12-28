package parties

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"aphel/contracts/crm"
	"aphel/contracts/party"
	"aphel/contracts/tickets"
	"aphel/mailtext"
	"aphel/module"
	"aphel/modules/tickets/desk"
	directory "aphel/party"
	"aphel/query"
	"aphel/record"
	"aphel/records"
	"aphel/text"
)

const (
	OwnCompany = "own_company_id"

	page          = 200
	mostCompanies = 4_000
	shortestName  = 10
	shortestLabel = 4
	digitsOfCPF   = 11
)

var (
	written    = regexp.MustCompile(`\b\d{2}\.?\d{3}\.?\d{3}/?\d{4}-?\d{2}\b`)
	legalWords = []string{"ltda", "me", "epp", "eireli", "mei", "sa", "s", "a", "ss", "limitada"}
)

type Company struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	person bool
}

type Choice struct {
	Company string
	Options []Company
}

func words(written string) string {
	return " " + strings.Join(strings.FieldsFunc(text.Fold(written), func(letter rune) bool {
		return !unicode.IsLetter(letter) && !unicode.IsNumber(letter)
	}), " ") + " "
}

func core(name string) string {
	parts := strings.Fields(words(name))
	for len(parts) > 1 && slices.Contains(legalWords, parts[len(parts)-1]) {
		parts = parts[:len(parts)-1]
	}
	return " " + strings.Join(parts, " ") + " "
}

func companyIn(values record.Values) (Company, bool) {
	id, _ := values["id"].(string)
	name, _ := values["name"].(string)
	tax, _ := values["tax_id"].(string)
	return Company{id, name, len(text.Digits(tax)) == digitsOfCPF}, id != "" && strings.TrimSpace(name) != ""
}

func companiesIn(found []record.Values) []Company {
	var companies []Company
	for _, values := range found {
		if company, valid := companyIn(values); valid {
			companies = append(companies, company)
		}
	}
	return companies
}

func Load(ctx context.Context, ids []string) ([]Company, error) {
	var companies []Company
	for _, id := range ids {
		values, err := desk.Load(ctx, crm.Company, id)
		if err != nil {
			return nil, err
		}
		companies = append(companies, companiesIn([]record.Values{values})...)
	}
	return companies, nil
}

func add(known []Company, found ...Company) []Company {
	for _, company := range found {
		if !slices.Contains(known, company) {
			known = append(known, company)
		}
	}
	return known
}

func byDocument(ctx context.Context, message string) ([]Company, error) {
	documents := written.FindAllString(message, -1)
	slices.Sort(documents)
	var found []Company
	for _, document := range slices.Compact(documents) {
		matches, err := directory.Find(ctx, directory.Lookup{Scheme: party.CNPJ, Values: []string{document}, Types: []string{crm.Company}})
		if err != nil {
			return nil, err
		}
		if len(matches) != 1 {
			continue
		}
		loaded, err := Load(ctx, []string{matches[0].Record.ID})
		if err != nil {
			return nil, err
		}
		found = append(found, loaded...)
	}
	return found, nil
}

type Registered struct {
	companies []Company
	loaded    bool
}

func (r *Registered) load(ctx context.Context) error {
	for offset := 0; !r.loaded && offset < mostCompanies; offset += page {
		found, _, err := records.Rows(ctx, crm.Company, &query.Query{Offset: offset, Limit: page})
		if err != nil {
			return err
		}
		r.companies = append(r.companies, companiesIn(found)...)
		if len(found) < page {
			break
		}
	}
	r.loaded = true
	return nil
}

func byName(registered []Company, message string) []Company {
	message = words(message)
	var names []string
	var found []Company
	for _, company := range registered {
		name := core(company.Name)
		if utf8.RuneCountInString(strings.TrimSpace(name)) >= shortestName && strings.Contains(message, name) {
			names, found = append(names, name), append(found, company)
		}
	}
	var kept []Company
	for index, name := range names {
		repeated, inside := 0, false
		for _, other := range names {
			if other == name {
				repeated++
			} else {
				inside = inside || strings.Contains(other, name)
			}
		}
		if !inside && repeated == 1 {
			kept = append(kept, found[index])
		}
	}
	return kept
}

func label(company *Company) string {
	first, _, _ := strings.Cut(strings.TrimSpace(core(company.Name)), " ")
	return first
}

func byLabel(own []Company, message string) []Company {
	message = words(message)
	times := map[string]int{}
	for index := range own {
		times[label(&own[index])]++
	}
	var found []Company
	for index := range own {
		name := label(&own[index])
		if utf8.RuneCountInString(name) >= shortestLabel && times[name] == 1 && strings.Contains(message, " "+name+" ") {
			found = append(found, own[index])
		}
	}
	return found
}

func (r *Registered) Mentioned(ctx context.Context, message string) ([]Company, error) {
	found, err := byDocument(ctx, message)
	if err != nil {
		return nil, err
	}
	if err := r.load(ctx); err != nil {
		return nil, err
	}
	found = add(found, byName(r.companies, message)...)
	settings, err := module.SettingsOf(ctx, tickets.Key)
	if err != nil {
		return nil, err
	}
	office := settings.Text(OwnCompany)
	return slices.DeleteFunc(found, func(company Company) bool { return company.ID == office }), nil
}

func (c *Company) onlySigns(message, sender string) bool {
	name := core(c.Name)
	if sender == name {
		return true
	}
	if !c.person {
		return false
	}
	for line := range strings.Lines(message) {
		if line = words(line); strings.Contains(line, name) && line != name {
			return false
		}
	}
	return true
}

func Own(ctx context.Context, contact string) ([]Company, error) {
	if contact == "" {
		return nil, nil
	}
	ids, err := directory.CompaniesOf(ctx, contact)
	if err != nil {
		return nil, err
	}
	return Load(ctx, ids)
}

type Source struct {
	Contact      string
	Subject      string
	Message      string
	SenderName   string
	Conversation string
}

func Choose(ctx context.Context, source *Source) (*Choice, error) {
	own, err := Own(ctx, source.Contact)
	if err != nil {
		return nil, err
	}
	sender, registered := words(source.SenderName), &Registered{}
	var named []Company
	for place, message := range []string{source.Subject, mailtext.Reply(source.Message)} {
		found, err := registered.Mentioned(ctx, message)
		if err != nil {
			return nil, err
		}
		found = add(found, byLabel(own, message)...)
		if place > 0 && message != source.Subject && (len(found) > 1 || len(own) > 0) {
			found = slices.DeleteFunc(found, func(company Company) bool { return company.onlySigns(message, sender) })
		}
		if len(found) == 1 {
			return &Choice{found[0].ID, own}, nil
		}
		named = add(named, found...)
	}
	if len(named) > 0 {
		return &Choice{Options: named}, nil
	}
	choice := &Choice{Options: own}
	if source.Conversation != "" {
		if choice.Company, err = lastCompany(ctx, source.Conversation); err != nil || choice.Company != "" {
			return choice, err
		}
	}
	if len(own) == 1 {
		choice.Company = own[0].ID
	}
	return choice, nil
}
