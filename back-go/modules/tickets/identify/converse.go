package identify

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"aphel/contracts/ai"
	"aphel/contracts/crm"
	"aphel/modules/tickets/desk"
	"aphel/modules/tickets/dialogue"
	"aphel/record"
	"aphel/text"
)

const (
	identifyTask = "tickets.identify"
	longestText  = 4_000
	mostAnswers  = 4
	mostTokens   = 1_500
	mostTerms    = 5
	searchRounds = 2

	prompt = "You help a person at a service team find out who sent a request and which company they speak for, so the request can be filed under the right customer. You receive the message, the sender's address or phone number, the name they used, the contact already linked when there is one, and candidates: contacts and companies already registered that may match, found by address, phone, email domain, company tax id (CNPJ) or name. Talk to the person in the organization's language, in short, plain sentences, never with technical words such as field, record, id, JSON or prompt.\n\nYour goal is a proposal with one contact and the one company the request is about.\n\nHow to talk:\n- Ask one question per turn, at most one or two sentences, and offer 2 to 4 short answers in options when the answer is a choice, such as the names of the likely companies, plus an option meaning the sender is a private person with no company. The person can always type something else.\n- Never ask what the signature, the email domain, the message or the candidates already make clear. When one candidate clearly matches, propose it right away.\n- Candidates are only a first search. Whenever the message, its signature or the person names a company, a trade name, a CNPJ, an email domain or a person that is not among the candidates, put the shortest distinctive form of each in search (the name itself, a word or two, never a sentence) and the system searches the registered contacts and companies and asks you again with what it found. already_searched lists what was searched in this turn; never repeat those. Only say a company is not registered after searching for it, and then offer to try another name.\n- Ask at most three questions. Send a proposal as soon as you know who it is, or when the person asks you to finish. When the person asks for changes to a proposal, send a new complete proposal.\n\nProposal rules:\n- contact.existing_id: the id of a candidate contact when the sender is that person; otherwise empty and fill first_name, last_name, email and phone with what the message and the person said. Use the sender's address or phone number as the contact's email or phone.\n- company.mode: existing (a candidate company, its id in company.existing_id), new (fill name and, only when known, domain, cnpj and phone) or none (a private person or the company is unknown).\n- One person may speak for several companies. Propose the company this request is about, even when the contact is registered in another one: the contact keeps the companies they already have and gains this one. When the message does not say which company it is about, propose the one the contact already has, or ask when there are several.\n- other_company_ids: ids of other candidate companies this same message also makes requests for, or that the person says the contact also speaks for. Leave it empty otherwise.\n- When new_companies_allowed is false, companies come from another system: never use company.mode new; pick a candidate company or none. When new_contacts_allowed is false, always pick a candidate contact.\n- company.domain only for a company's own email or website domain, never for webmail such as gmail.com or hotmail.com.\n- Never invent a name, CNPJ, phone number or address. Leave a value empty when you do not know it.\n- message: for a question, the question; for a proposal, one or two sentences saying who the contact and the company will be and that the person can ask for changes."
)

var Task = ai.Task{Key: identifyTask, Tier: ai.Strong, LabelPT: "Identificar contato e empresa de um pedido", LabelEN: "Identify the contact and company of a request"}

type reply struct {
	Kind      string    `json:"kind"`
	Message   string    `json:"message"`
	Options   []string  `json:"options"`
	Proposal  *proposal `json:"proposal"`
	Companies bool      `json:"companies"`
}

type answer struct {
	Kind    string          `json:"kind"`
	Message string          `json:"message"`
	Options []string        `json:"options"`
	Search  []string        `json:"search"`
	Contact json.RawMessage `json:"contact"`
	Company json.RawMessage `json:"company"`
	Others  []string        `json:"other_company_ids"`
}

func schema() any {
	written, texts := dialogue.Written(), dialogue.Strings()
	contact := dialogue.Shape(map[string]any{"existing_id": written, "first_name": written, "last_name": written, "email": written, "phone": written},
		"existing_id", "first_name", "last_name", "email", "phone")
	company := dialogue.Shape(map[string]any{
		"mode": dialogue.Among(existing, brandNew, none), "existing_id": written, "name": written, "domain": written, "cnpj": written, "phone": written,
	}, "mode", "existing_id", "name", "domain", "cnpj", "phone")
	return dialogue.Shape(map[string]any{
		"kind": dialogue.Among(dialogue.Question, dialogue.Proposal), "message": written, "options": texts, "search": texts,
		"contact": contact, "company": company, "other_company_ids": texts,
	}, "kind", "message", "options", "search", "contact", "company", "other_company_ids")
}

type companyCard struct {
	CNPJ   string `json:"cnpj"`
	Domain string `json:"domain"`
	Email  string `json:"email"`
	ID     string `json:"id"`
	Name   string `json:"name"`
	Phone  string `json:"phone"`
}

type contactCard struct {
	Company *companyCard `json:"company"`
	Email   string       `json:"email"`
	ID      string       `json:"id"`
	Name    string       `json:"name"`
	Phone   []string     `json:"phone"`
}

type cards struct {
	companies map[string]*companyCard
}

func (c *cards) load(ctx context.Context, ids []string) error {
	missing := slices.DeleteFunc(slices.Clone(ids), func(id string) bool { _, known := c.companies[id]; return known || id == "" })
	slices.Sort(missing)
	found, err := desk.LoadAll(ctx, crm.Company, slices.Compact(missing))
	for _, values := range found {
		card := &companyCard{ID: desk.Text(values, "id"), Name: desk.Text(values, "name"), Domain: desk.Text(values, "domain")}
		card.CNPJ, card.Email, card.Phone = desk.Text(values, "tax_id"), desk.Text(values, "email"), desk.Text(values, "phone")
		c.companies[card.ID] = card
	}
	return err
}

func (c *cards) contact(values record.Values) *contactCard {
	card := &contactCard{ID: desk.Text(values, "id"), Name: fullName(values), Email: desk.Text(values, "email"), Phone: []string{}}
	for _, key := range []string{"mobile", "phone"} {
		if phone := desk.Text(values, key); phone != "" {
			card.Phone = append(card.Phone, phone)
		}
	}
	card.Company = c.companies[desk.Text(values, "company_id")]
	return card
}

func contextOf(ctx context.Context, about *subject, found *candidates, allowed *creation, searched []string) (any, error) {
	people, err := desk.LoadAll(ctx, crm.Contact, found.contacts)
	if err != nil {
		return nil, err
	}
	ids := slices.Clone(found.companies)
	for _, contact := range people {
		ids = append(ids, desk.Text(contact, "company_id"))
	}
	known := &cards{companies: map[string]*companyCard{}}
	if err := known.load(ctx, append(ids, desk.Text(about.contact, "company_id"))); err != nil {
		return nil, err
	}
	contacts, companies := []*contactCard{}, []*companyCard{}
	for _, contact := range people {
		contacts = append(contacts, known.contact(contact))
	}
	for _, id := range found.companies {
		if card := known.companies[id]; card != nil {
			companies = append(companies, card)
		}
	}
	var current *contactCard
	if about.contact != nil {
		current = known.contact(about.contact)
	}
	language, err := desk.Locale(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"language":        language,
		"message":         map[string]any{"subject": about.title, "text": text.Truncate(about.message, longestText), "sender": about.sender, "sender_name": about.senderName},
		"current_contact": current, "candidate_contacts": contacts, "candidate_companies": companies, "already_searched": append([]string{}, searched...),
		"companies_available": allowed.companies, "new_companies_allowed": allowed.newCompanies(), "new_contacts_allowed": allowed.contactsKeptBy == "",
	}, nil
}

func newTerms(asked, searched []string) []string {
	var terms []string
	for _, written := range asked {
		term := termOf(written)
		known := func(other string) bool { return strings.EqualFold(other, term) }
		if term != "" && !slices.ContainsFunc(searched, known) && !slices.ContainsFunc(terms, known) {
			terms = append(terms, term)
		}
	}
	return terms[:min(len(terms), mostTerms)]
}

func converse(ctx, elevated context.Context, about *subject, lines []dialogue.Line) (*reply, error) {
	allowed, err := creationOf(elevated)
	if err != nil {
		return nil, err
	}
	found, err := candidatesFor(elevated, about, dialogue.Answers(lines), allowed)
	if err != nil {
		return nil, err
	}
	var written answer
	var searched []string
	for round := 1; ; round++ {
		described, err := contextOf(elevated, about, found, allowed, searched)
		if err != nil {
			return nil, err
		}
		written = answer{}
		turn := dialogue.Turn{Task: identifyTask, About: about.ref, System: prompt, Name: "identify", Schema: schema(), MaxTokens: mostTokens, Answers: mostAnswers, Lines: lines}
		if err := turn.Ask(ctx, described, &written); err != nil {
			return nil, err
		}
		asked := newTerms(written.Search, searched)
		if len(asked) == 0 || round >= searchRounds {
			break
		}
		if err := found.lookUp(elevated, asked, askedSearch); err != nil {
			return nil, err
		}
		searched = append(searched, asked...)
	}
	said := &reply{Kind: dialogue.KindOf(written.Kind), Message: strings.TrimSpace(written.Message), Options: dialogue.Options(written.Options), Companies: allowed.companies}
	if said.Kind != dialogue.Proposal {
		return said, nil
	}
	said.Proposal = &proposal{Contact: dialogue.Part[contactDraft](written.Contact), Company: dialogue.Part[companyDraft](written.Company)}
	for _, id := range written.Others {
		said.Proposal.Others = append(said.Proposal.Others, company{ID: id})
	}
	_, err = said.Proposal.settle(elevated, about, allowed)
	return said, err
}
