package party

import (
	"context"
	"slices"
	"strings"

	"aphel/field"
	"aphel/module"
	"aphel/record"
)

const (
	KeyContactPoints = "party.contact_points"

	CPF  = "cpf"
	CNPJ = "cnpj"
)

var Contract = module.Contract{Name: "party", Version: "1.0.0", Keys: []module.ContractKey{
	{Key: "party.associations", Kind: module.ExtensionPointKey, Description: "Owner-provided associated record identities for parties"},
	{Key: KeyContactPoints, Kind: module.ExtensionPointKey, Description: "Entity field mappings for party email, phone and web contact points and for identifiers such as CPF or CNPJ"},
	{Key: "party.capture_defaults", Kind: module.ExtensionPointKey, Description: "Optional owner-provided initial fields for captured parties"},
}}

type PointKind string

const (
	Email PointKind = "email"
	Phone PointKind = "phone"
	Web   PointKind = "web"
)

type Point struct {
	Field string    `json:"field"`
	Kind  PointKind `json:"kind"`
}

type Identifier struct {
	Field  string `json:"field"`
	Scheme string `json:"scheme"`
}

type ContactPoints struct {
	Points      []Point      `json:"points"`
	Identifiers []Identifier `json:"identifiers"`
}

func (c ContactPoints) Trait() record.Traits {
	c.Points, c.Identifiers = slices.Concat([]Point{}, c.Points), slices.Concat([]Identifier{}, c.Identifiers)
	return record.Traits{KeyContactPoints: c}
}

func PointsOf(entity *record.Entity) (points ContactPoints, declared bool) {
	points, declared, err := record.TraitOf[ContactPoints](entity, KeyContactPoints)
	return points, declared && err == nil
}

func (c ContactPoints) Fields(kind PointKind) []string {
	var fields []string
	for _, point := range c.Points {
		if point.Kind == kind {
			fields = append(fields, point.Field)
		}
	}
	return fields
}

func (c ContactPoints) IdentifierFields(scheme string) []string {
	var fields []string
	for _, identifier := range c.Identifiers {
		if identifier.Scheme == scheme {
			fields = append(fields, identifier.Field)
		}
	}
	return fields
}

func (c ContactPoints) Every() []string {
	var fields []string
	add := func(name string) {
		if !slices.Contains(fields, name) {
			fields = append(fields, name)
		}
	}
	for _, point := range c.Points {
		add(point.Field)
	}
	for _, identifier := range c.Identifiers {
		add(identifier.Field)
	}
	return fields
}

var personalDomains = strings.Fields(`gmail.com googlemail.com outlook.com outlook.com.br hotmail.com hotmail.com.br live.com msn.com
	yahoo.com yahoo.com.br ymail.com icloud.com me.com mac.com aol.com uol.com.br bol.com.br terra.com.br ig.com.br globo.com
	globomail.com r7.com zipmail.com.br protonmail.com proton.me pm.me gmx.com gmx.net mail.com zoho.com yandex.com tutanota.com`)

func PersonalDomain(domain string) bool {
	return slices.Contains(personalDomains, strings.ToLower(strings.TrimSpace(domain)))
}

func PhoneField(key string, labels field.Labels) record.Field {
	return record.Field{Key: key, Labels: labels, Type: field.Phone, Searchable: true, Config: field.Config{Country: "BR"}}
}

func masked(key string, labels field.Labels, mask field.Mask) record.Field {
	return record.Field{Key: key, Labels: labels, Type: field.Text, Config: field.Config{Mask: mask}}
}

func Mask(scheme string) field.Mask {
	if scheme == CPF || scheme == CNPJ {
		return field.Mask(scheme)
	}
	return ""
}

func IdentifierField(key, scheme string) record.Field {
	name := strings.ToUpper(scheme)
	declared := masked(key, field.Localized(name, name), Mask(scheme))
	declared.Searchable = true
	return declared
}

func TaxIDField(key string) record.Field {
	declared := masked(key, field.Localized("CPF/CNPJ", "CPF/CNPJ"), "cpf_cnpj")
	declared.Searchable = true
	return declared
}

func AddressFields() []record.Field {
	return []record.Field{
		masked("address_street", field.Localized("Street", "Logradouro"), ""),
		masked("address_number", field.Localized("Number", "Número"), ""),
		masked("address_complement", field.Localized("Address line 2", "Complemento"), ""),
		masked("address_district", field.Localized("District", "Bairro"), ""),
		masked("address_city", field.Localized("City", "Cidade"), ""),
		masked("address_state", field.Localized("State", "Estado"), "uf"),
		masked("address_postal_code", field.Localized("Postal code", "CEP"), "cep"),
		masked("address_country", field.Localized("Country", "País"), ""),
	}
}

type CaptureDefaults func(ctx context.Context, kind string) (map[string]any, error)

type Associations struct {
	Target string
	Linked func(ctx context.Context, partyType string, ids []string) ([]string, error)
}
