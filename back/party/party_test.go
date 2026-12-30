package party

import (
	"slices"
	"testing"

	contract "aphel/contracts/party"
	"aphel/record"
)

func TestPhoneVariantsWithAndWithoutTheNinthDigit(t *testing.T) {
	for written, expected := range map[string][]string{
		"(11) 98888-7777": {"+5511988887777", "+551188887777"},
		"551188887777":    {"+5511988887777", "+551188887777"},
		"(11) 3333-4444":  {"+551133334444"},
		"+1 212 555 2368": {"+12125552368"},
		"abc":             nil,
	} {
		if variants := PhoneVariants(written); !slices.Equal(variants, expected) {
			t.Errorf("%s: %v", written, variants)
		}
	}
}

func TestIdentifiers(t *testing.T) {
	if NormalizeIdentifier("cpf", "529.982.247-25") != "52998224725" {
		t.Error(NormalizeIdentifier("cpf", "529.982.247-25"))
	}
	if NormalizeIdentifier("cpf", "111") != "" || NormalizeIdentifier("vat", "ab-12") != "AB12" {
		t.Error("identifiers")
	}
}

func TestContactPointsSurviveAsTrait(t *testing.T) {
	points := contract.ContactPoints{Points: []contract.Point{{Field: "email", Kind: contract.Email}, {Field: "mobile", Kind: contract.Phone}}, Identifiers: []contract.Identifier{{Field: "cpf", Scheme: contract.CPF}}}
	entity := &record.Entity{Traits: points.Trait()}
	lookup := Lookup{Kind: contract.Phone, Values: []string{"(11) 98888-7777"}}
	if keys := lookup.fields(entity); !slices.Equal(keys, []string{"mobile"}) {
		t.Error(keys)
	}
	matched := lookup.matched(entity, record.Values{"id": "1", "mobile": "+551188887777"}, []string{"mobile"}, lookup.normalized())
	if len(matched) != 1 || matched[0].Value != "+551188887777" {
		t.Errorf("%+v", matched)
	}
	if every := points.Every(); !slices.Equal(every, []string{"email", "mobile", "cpf"}) {
		t.Error(every)
	}
}
