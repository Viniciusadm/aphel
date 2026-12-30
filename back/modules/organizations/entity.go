package organizations

import (
	"context"

	"aphel/contracts/automation"
	"aphel/contracts/crm"
	"aphel/contracts/exports"
	"aphel/contracts/imports"
	"aphel/contracts/organizations"
	contract "aphel/contracts/party"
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
	kind    = organizations.Record
	table   = "organizations"
	invalid = "invalid company"

	nameField    = "name"
	domainField  = "domain"
	websiteField = "website"
	parentField  = "parent_company_id"

	eventUpdated  = "company.updated"
	eventRestored = "company.restored"
)

var sizes = []field.Choice{
	size("size_1_10", "1–10"), size("size_11_50", "11–50"), size("size_51_200", "51–200"),
	size("size_201_500", "201–500"), size("size_501_1000", "501–1000"), size("size_1001_plus", "1001+"),
}

func size(value, label string) field.Choice {
	return field.Choice{Value: value, Labels: field.Localized(label, label)}
}

func declared(key, english, portuguese string, shape field.Type) record.Field {
	return record.Field{Key: key, Labels: field.Localized(english, portuguese), Type: shape}
}

func companyFields() []record.Field {
	name := declared(nameField, "Name", "Nome", field.Text)
	name.Required, name.Searchable = true, true
	domain := declared(domainField, "Domain", "Domínio", field.Text)
	domain.Searchable = true
	sized := declared("size_range", "Size", "Porte", field.Select)
	sized.Options = sizes
	address := declared("email", "Email", "E-mail", field.Email)
	address.Searchable = true
	fields := []record.Field{
		name, domain,
		declared(websiteField, "Website", "Site", field.URL),
		declared("industry", "Segment", "Segmento", field.Text),
		sized, contract.PhoneField("phone", field.Localized("Phone", "Telefone")), address, contract.TaxIDField("tax_id"),
		declared("owner_id", "Owner", "Responsável", field.User),
	}
	fields = append(append(fields, contract.AddressFields()...),
		declared("description", "Description", "Descrição", field.LongText),
		declared("source", "Source", "Origem", field.Text),
		record.Lookup(parentField, field.Localized("Parent company", "Empresa matriz"), kind))
	return append(append(fields, crm.EmailEngagementFields()...), record.Timestamps()...)
}

var entity = &record.Entity{
	Type: kind, Event: "company", Table: table, Storage: record.Native, Title: nameField,
	OwnerColumn: "owner_id", DeletedColumn: "deleted_at", ArchivedColumn: "archived_at",
	Hierarchy: &record.Hierarchy{ParentColumn: parentField},
	Read:      organizations.Read, Create: organizations.Create, Update: organizations.Update, Delete: organizations.Delete,
	Fields: companyFields(),
	Relations: []record.Relation{
		record.One("parent_company", field.Localized("Parent company", "Empresa matriz"), kind, parentField),
		record.Many("subsidiaries", field.Localized("Branches", "Filiais"), kind, parentField),
		record.Many("people", field.Localized("Contacts", "Contatos"), crm.Contact, "company_id"),
		record.Many("deals", field.Localized("Deals", "Oportunidades"), crm.Deal, "company_id"),
		crm.ActivitiesRelation(),
	},
	Traits: record.Flags(
		tagging.Taggable, "scoring.subject", "records.relatable", imports.Importable, exports.Exportable, "privacy.personal_data",
		"notifications.subject", automation.Subject, "validation_rules.subject", record.PrimaryType,
	).With(contract.ContactPoints{
		Points:      []contract.Point{{Field: domainField, Kind: contract.Web}, {Field: "email", Kind: contract.Email}},
		Identifiers: []contract.Identifier{{Field: "tax_id", Scheme: contract.CNPJ}, {Field: "tax_id", Scheme: contract.CPF}},
	}.Trait()).With(record.Traits{
		imports.FieldPolicy:   importPolicy,
		record.WebPath:        "organizations",
		record.PluralLabels:   field.Localized("Companies", "Empresas"),
		record.SingularLabels: field.Localized("Company", "Empresa"),
	}),
	Bulk:         []string{nameField, domainField, websiteField, "industry", "size_range", "phone", "email", "owner_id", "description", "source"},
	Aliases:      []record.Alias{{Column: domainField, As: record.Domain}},
	FreeText:     []string{"description"},
	Locked:       []string{nameField},
	RestoreOrder: record.RestoredFirst,
}

func missing() error {
	return fault.New(fault.NotFound, "company_not_found", "company was not found")
}

var writing = &records.Kind{
	Invalid:  invalid,
	Missing:  missing,
	Together: true,
	Kept:     crm.EmailEngagementKeys(),
	Search:   party.SearchTerm,
	Parsers: party.WithAddress(map[string]records.Parser{
		nameField: native.Text(255), domainField: party.Domain, "industry": native.Text(140), "size_range": native.OneOf(sizes),
		"tax_id": native.Masked("cpf_cnpj"), "description": native.Text(native.LongText), "source": native.Text(140),
	}),
	Body:    native.Body[request, *request],
	Prepare: prepare,
	Columns: native.Author,
	Removed: detachChildren,
	Payload: func(verb string, write *record.Write) any {
		if verb == "updated" {
			return nil
		}
		return map[string]any{nameField: write.Values[nameField]}
	},
	Show: func(ctx context.Context, shown *record.Entity, ids []string) ([]record.Values, error) {
		items, err := records.Details(ctx, shown, ids)
		if err != nil {
			return nil, err
		}
		return items, records.Show(ctx, shown, items)
	},
}

func init() { entity.Handler = writing }

type request struct {
	Name     payload.Optional[string] `json:"name"`
	Domain   payload.Optional[string] `json:"domain"`
	Website  payload.Optional[string] `json:"website"`
	Industry payload.Optional[string] `json:"industry"`
	Size     payload.Optional[string] `json:"size_range"`
	Phone    payload.Optional[string] `json:"phone"`
	Email    payload.Optional[string] `json:"email"`
	TaxID    payload.Optional[string] `json:"tax_id"`
	OwnerID  payload.Optional[string] `json:"owner_id"`
	party.Address
	Description payload.Optional[string] `json:"description"`
	Source      payload.Optional[string] `json:"source"`
	ParentID    payload.Optional[string] `json:"parent_company_id"`
	Custom      *record.Values           `json:"custom_fields"`
	Contributed payload.Rest
}

type given struct{ domain, website bool }

func (r *request) Input(owner *record.Entity) *records.Input {
	input := native.InputOf(owner, r, r.Custom, r.Contributed)
	input.Extra = &given{domain: r.Domain.Set, website: r.Website.Set}
	return input
}

func prepare(ctx context.Context, tx *database.Tx, draft *record.Draft, problems *fault.Problems) (record.WriteHook, error) {
	if sent, known := draft.Extra.(*given); known && sent.website && !sent.domain && field.Empty(draft.Values[domainField]) {
		website, _ := draft.Values[websiteField].(string)
		if domain := party.NormalizeDomain(website); domain != "" && !problems.On(websiteField) {
			draft.Values[domainField] = domain
		}
	}
	if problems.On(parentField) {
		return nil, nil
	}
	return nil, checkParent(ctx, tx, draft)
}
