package people

import (
	"context"
	"encoding/json"
	"strings"
	"unicode"

	"aphel/contracts/automation"
	"aphel/contracts/crm"
	"aphel/contracts/exports"
	"aphel/contracts/imports"
	contract "aphel/contracts/party"
	"aphel/contracts/people"
	"aphel/contracts/tagging"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/native"
	"aphel/party"
	"aphel/payload"
	"aphel/record"
	"aphel/records"
)

const (
	kind  = people.Record
	table = "people"

	nameField    = "name"
	firstField   = "first_name"
	lastField    = "last_name"
	companyField = "company_id"
	jobField     = "job_title"
)

func declared(key, english, portuguese string, shape field.Type) record.Field {
	return record.Field{Key: key, Labels: field.Localized(english, portuguese), Type: shape}
}

func searched(known record.Field) record.Field {
	known.Searchable = true
	return known
}

func personal(fields ...record.Field) []record.Field {
	for index := range fields {
		fields[index].Personal = true
	}
	return fields
}

func personFields() []record.Field {
	name := searched(declared(nameField, "Full name", "Nome completo", field.Text))
	name.Column, name.ReadOnly = "full_name", true
	first := searched(declared(firstField, "Name", "Nome", field.Text))
	first.Required = true
	fields := append(personal(
		name, first, searched(declared(lastField, "Last name", "Sobrenome", field.Text)), searched(declared("email", "Email", "E-mail", field.Email)),
		contract.PhoneField("phone", field.Localized("Phone", "Telefone")), contract.PhoneField("mobile", field.Localized("Mobile", "Celular")),
		contract.IdentifierField("tax_id", contract.CPF),
	),
		declared(jobField, "Job title", "Cargo", field.Text),
		record.Lookup(companyField, field.Localized("Company", "Empresa"), crm.Company),
		declared("owner_id", "Owner", "Responsável", field.User))
	fields = append(append(fields, personal(contract.AddressFields()...)...),
		declared("source", "Source", "Origem", field.Text), declared("notes", "Notes", "Observações", field.LongText))
	return append(append(fields, crm.EmailEngagementFields()...), record.Timestamps()...)
}

var entity = &record.Entity{
	Type: kind, Event: "contact", Table: table, Storage: record.Native, Title: nameField,
	OwnerColumn: "owner_id", DeletedColumn: "deleted_at", ArchivedColumn: "archived_at",
	Read: people.Read, Create: people.Create, Update: people.Update, Delete: people.Delete,
	Fields:     personFields(),
	References: []record.Reference{{Field: companyField, Target: crm.Company, OnDelete: record.Clear}},
	Relations: []record.Relation{
		record.One("company", field.Localized("Company", "Empresa"), crm.Company, companyField),
		record.Many("deals", field.Localized("Deals", "Oportunidades"), crm.Deal, "contact_id"),
		crm.ActivitiesRelation(),
	},
	Traits: record.Flags(
		tagging.Taggable, "scoring.subject", "records.relatable", imports.Importable, exports.Exportable, crm.Sequenceable,
		"privacy.personal_data", "notifications.subject", automation.Subject, "validation_rules.subject", record.PrimaryType,
	).With(contract.ContactPoints{
		Points:      []contract.Point{{Field: "email", Kind: contract.Email}, {Field: "mobile", Kind: contract.Phone}, {Field: "phone", Kind: contract.Phone}},
		Identifiers: []contract.Identifier{{Field: "tax_id", Scheme: contract.CPF}},
	}.Trait()).With(record.Traits{
		imports.FieldPolicy:   importPolicy,
		record.WebPath:        "people",
		record.PluralLabels:   field.Localized("Contacts", "Contatos"),
		record.SingularLabels: field.Localized("Contact", "Contato"),
	}),
	Bulk:         []string{firstField, lastField, "email", "phone", "mobile", jobField, companyField, "owner_id", "source", "notes"},
	Aliases:      []record.Alias{{Column: "email", As: record.Lowercase}},
	Related:      []record.Related{{Column: companyField, Type: crm.Company}},
	FreeText:     []string{"notes"},
	Locked:       []string{nameField, firstField, lastField},
	RestoreOrder: 1,
}

func missing() error {
	return fault.New(fault.NotFound, "contact_not_found", "contact was not found")
}

var writing = &records.Kind{
	Invalid:  "invalid contact",
	Missing:  missing,
	Together: true,
	Kept:     append(crm.EmailEngagementKeys(), nameField),
	Search:   party.SearchTerm,
	Parsers: party.WithAddress(map[string]records.Parser{
		firstField: native.Text(140), lastField: native.Text(140), jobField: native.Text(140), "source": native.Text(140),
		"tax_id": native.Masked(contract.CPF), "notes": native.Text(native.LongText),
	}),
	Body:    readBody,
	Columns: native.Author,
	Storing: dropRepeatedLink,
	Payload: payloadOf,
	Routed:  show,
}

func init() { entity.Handler = writing }

type request struct {
	FirstName payload.Optional[string] `json:"first_name"`
	LastName  payload.Optional[string] `json:"last_name"`
	Email     payload.Optional[string] `json:"email"`
	Phone     payload.Optional[string] `json:"phone"`
	Mobile    payload.Optional[string] `json:"mobile"`
	TaxID     payload.Optional[string] `json:"tax_id"`
	JobTitle  payload.Optional[string] `json:"job_title"`
	CompanyID payload.Optional[string] `json:"company_id"`
	OwnerID   payload.Optional[string] `json:"owner_id"`
	party.Address
	Source      payload.Optional[string] `json:"source"`
	Notes       payload.Optional[string] `json:"notes"`
	Custom      *record.Values           `json:"custom_fields"`
	Contributed payload.Rest
}

func (r *request) Input(owner *record.Entity) *records.Input {
	return native.InputOf(owner, r, r.Custom, r.Contributed)
}

func readBody(owner *record.Entity, written json.RawMessage) (*records.Input, error) {
	var content any
	if err := payload.Decode(written, &content); err != nil {
		return nil, err
	}
	body, _ := content.(record.Values)
	if body == nil {
		body = record.Values{}
	}
	nameParts(body)
	ready, err := payload.Encode(body)
	if err != nil {
		return nil, err
	}
	return native.Body[request](owner, ready)
}

func nameParts(body record.Values) {
	name, named := body[nameField].(string)
	delete(body, nameField)
	if body[firstField] != nil || !named {
		return
	}
	if body[lastField] != nil {
		body[firstField] = name
		return
	}
	first, last := splitName(name)
	if body[firstField] = first; last != "" {
		body[lastField] = last
	}
}

func splitName(name string) (first, last string) {
	name = strings.TrimSpace(name)
	place := strings.IndexFunc(name, unicode.IsSpace)
	if place < 0 {
		return name, ""
	}
	return name[:place], strings.TrimSpace(name[place:])
}

func fullName(values record.Values) string {
	first, _ := values[firstField].(string)
	last, _ := values[lastField].(string)
	return strings.TrimSpace(strings.TrimSpace(first) + " " + strings.TrimSpace(last))
}

func payloadOf(verb string, write *record.Write) any {
	switch verb {
	case "updated":
		return nil
	case "created":
		return map[string]any{nameField: fullName(write.Values), companyField: write.Values[companyField]}
	}
	return map[string]any{nameField: fullName(write.Values)}
}

func dropRepeatedLink(ctx context.Context, tx *database.Tx, draft *record.Draft) error {
	company, chosen := draft.Values[companyField].(string)
	if draft.Mode != record.Updating || !chosen || draft.Before.Values[companyField] == company {
		return nil
	}
	_, err := deleteLink(ctx, tx, draft.Record.ID, company)
	return err
}

func show(ctx context.Context, shown *record.Entity, ids []string) ([]record.Values, error) {
	items, err := records.Details(ctx, shown, ids)
	if err != nil {
		return nil, err
	}
	var wanted []string
	for _, item := range items {
		if company, linked := item[companyField].(string); linked {
			wanted = append(wanted, company)
		}
	}
	companies, err := companiesNamed(ctx, wanted)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		item["company"] = nil
		if company, linked := item[companyField].(string); linked && companies[company] != nil {
			item["company"] = companies[company].copied()
		}
	}
	return items, records.Show(ctx, shown, items)
}
