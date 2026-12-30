package duplicates

import (
	"slices"
	"testing"

	"aphel/field"
	"aphel/record"
)

func TestCompanySuffixesAndSmallMistakesAreIgnored(t *testing.T) {
	if name := companyName("Padaria do Sol S/A LTDA."); name != "padaria do sol" {
		t.Error(name)
	}
	if name := companyName("ME"); name != "me" {
		t.Error(name)
	}
	for _, known := range []struct {
		left, right string
		expected    bool
	}{{"ana souza", "ana sousa", true}, {"souza ana", "ana souza", true}, {"ana", "bia", false}, {"", "", false}} {
		if similar(known.left, known.right) != known.expected {
			t.Error(known)
		}
	}
}

func contacts() *kind { return &kind{&record.Entity{Type: "people.person", Title: "name"}, contact} }

func TestRulesCompareWhatIsFilled(t *testing.T) {
	k := contacts()
	left := &fingerprint{id: "1", name: "Ana Souza", email: "ANA@x.com", company: "c", phones: []string{"+55 11 98888-7777"}}
	right := &fingerprint{id: "2", name: "Ana Sousa", email: " ana@x.com", company: "c", phones: []string{"+5511988887777"}}
	if found := k.matched(left, right, k.rules()); !slices.Equal(found, []rule{byEmail, byPhone, byNameAndFirm}) {
		t.Error(found)
	}
	if found := k.matched(&fingerprint{id: "1"}, &fingerprint{id: "2"}, k.rules()); len(found) > 0 {
		t.Error(found)
	}
}

func TestTheWindowComparesInsideTheGroup(t *testing.T) {
	k := contacts()
	near := &window{kind: k, rules: k.rules(), pass: &pass{loweredColumns, []string{"email"}}}
	person := func(id, email string) *fingerprint { return &fingerprint{id: id, email: email} }
	if found := near.push([]byte("a"), person("b", "a@x")); len(found) > 0 {
		t.Error(found)
	}
	found := near.push([]byte("a"), person("a", "a@x"))
	if len(found) != 1 || found[0].pair != (pair{"a", "b"}) {
		t.Error(found)
	}
	if found := near.push([]byte("c"), person("c", "a@x")); len(found) > 0 {
		t.Error("another group was compared", found)
	}
}

func TestIdentifiersOfAProbeUseTheFieldOrTheColumn(t *testing.T) {
	k := &kind{&record.Entity{
		Type: "catalog_items.item", Title: "name", Fields: []record.Field{{Key: "name", Type: field.Text}, {Key: "sku", Column: "code", Type: field.Text}},
		Aliases: []record.Alias{{Column: "code", As: record.Lowercase}},
	}, generic}
	for _, values := range []map[string]string{{"sku": " A1 "}, {"code": "a1"}} {
		if found := (&probe{Values: values}).fingerprint(k); !slices.Equal(found.identifiers, []string{"code:a1"}) || found.id != nobody {
			t.Error(found)
		}
	}
}

func TestCustomObjectsHaveDetectionInAnyStorage(t *testing.T) {
	entity := func(storage record.Storage, custom *record.CustomLabels) *record.Entity {
		return &record.Entity{
			Type: "payroll.rubric", Title: "name", Storage: storage, Custom: custom, DeletedColumn: "deleted_at",
			Create: "payroll.rubric.create", Update: "payroll.rubric.update", Delete: "payroll.rubric.delete",
			Fields: []record.Field{{Key: "name", Type: field.Text}},
		}
	}
	for _, storage := range []record.Storage{record.Dynamic, record.Managed} {
		if found := kindOf(entity(storage, &record.CustomLabels{})); found == nil || found.family != generic {
			t.Error(storage, found)
		}
		if found := kindOf(entity(storage, nil)); found != nil {
			t.Error("without identifiers", storage, found)
		}
	}
}
