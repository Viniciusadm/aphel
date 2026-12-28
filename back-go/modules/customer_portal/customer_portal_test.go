package customer_portal

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"

	"aphel/contracts/portal"
	"aphel/contracts/site"
	"aphel/fault"
	"aphel/sitepack"
)

func TestTheAreaBundleIsValid(t *testing.T) {
	bundles, err := area{}.Bundles(t.Context())
	if err != nil || len(bundles) != 1 {
		t.Fatal(bundles, err)
	}
	if problems := sitepack.Check(&bundles[0]); len(problems) > 0 {
		t.Error(problems)
	}
}

func TestIdentifiersIgnorePunctuation(t *testing.T) {
	tax := identifier{Pattern: "[0-9A-Z]{12}[0-9]{2}|[0-9]{11}", Ignore: ". -/", Uppercase: true}
	for written, expected := range map[string]string{
		" 12.345.678/0001-95 ": "12345678000195", "12.abc.345/01de-35": "12ABC34501DE35", "123.456.789-09": "12345678909",
	} {
		if found, matches := tax.normalized(written); !matches || found != expected {
			t.Errorf("%q: %q, %v", written, found, matches)
		}
	}
	for _, written := range []string{"ana@example.com", "123", "123456789091"} {
		if found, matches := tax.normalized(written); matches {
			t.Errorf("%q matched as %q", written, found)
		}
	}
	if _, matches := (&identifier{Pattern: "("}).normalized("x"); matches {
		t.Error("an invalid pattern matched")
	}
}

func TestSectionsFollowTheRole(t *testing.T) {
	known := []entry{{Key: "open"}, {Key: "finance", roles: []string{"finance"}}, {Key: "payroll", roles: []string{"payroll"}}}
	for role, expected := range map[string][]string{portal.AdminRole: {"open", "finance", "payroll"}, "finance": {"open", "finance"}, "other": {"open"}} {
		var keys []string
		for _, section := range visibleTo(role, known) {
			keys = append(keys, section.Key)
		}
		if !slices.Equal(keys, expected) {
			t.Errorf("%s: %v", role, keys)
		}
	}
}

func TestLooseDeclarationsKeepTheirDefaults(t *testing.T) {
	if label := labelOf(json.RawMessage(`{"en":1}`), "docs"); !maps.Equal(label, map[string]string{"pt-BR": "docs"}) {
		t.Error(label)
	}
	if label := labelOf(json.RawMessage(`{"en":"Docs"}`), "docs"); label["en"] != "Docs" {
		t.Error(label)
	}
	if found := listOf[string](json.RawMessage(`["a",1,null,"b"]`)); !slices.Equal(found, []string{"a", "b"}) {
		t.Error(found)
	}
	if orderOf(nil) != usualOrder || orderOf(json.RawMessage(`"x"`)) != usualOrder || orderOf(json.RawMessage(`3`)) != 3 {
		t.Error("order")
	}
}

func TestBulkRequestsChooseCompanies(t *testing.T) {
	id := "0190a1b2-0000-7000-8000-000000000001"
	if found, err := (&bulkRequest{Companies: []string{id, " " + id}}).chosen(); err != nil || !slices.Equal(found, []string{id}) {
		t.Error(found, err)
	}
	if found, err := (&bulkRequest{All: true, Companies: []string{"x"}}).chosen(); err != nil || found != nil {
		t.Error(found, err)
	}
	for _, wrong := range []bulkRequest{{}, {Companies: []string{"x"}}, {Companies: make([]string, mostCompanies+1)}} {
		if _, err := wrong.chosen(); !fault.Is(err, codeRequest) {
			t.Error(len(wrong.Companies), err)
		}
	}
}

func TestOnlyLinkedCustomersEnter(t *testing.T) {
	if _, err := signedIn(nil); !fault.Is(err, codeSignIn) {
		t.Error(err)
	}
	if _, err := signedIn(&site.Customer{}); !fault.Is(err, codeNoAccess) {
		t.Error(err)
	}
	person := "0190a1b2-0000-7000-8000-000000000001"
	if found, err := signedIn(&site.Customer{PersonID: &person}); err != nil || found != person {
		t.Error(found, err)
	}
}

func TestDownloadsHaveSafeNames(t *testing.T) {
	if name := safeName("guia \"março\"\r\n_1.pdf"); name != "guia maro_1.pdf" {
		t.Errorf("%q", name)
	}
	if found := plainQuery("a=b+c&flag&d=%20"); !maps.Equal(found, map[string]string{"a": "b c", "d": "%20"}) {
		t.Error(found)
	}
}
