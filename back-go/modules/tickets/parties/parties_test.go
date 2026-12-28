package parties

import (
	"testing"
)

func named(names ...string) []Company {
	companies := make([]Company, len(names))
	for index, name := range names {
		companies[index] = Company{ID: name, Name: name}
	}
	return companies
}

func TestCompaniesAreFoundByWholeName(t *testing.T) {
	registered := named("Padaria Aurora Ltda", "Padaria Aurora Centro ME", "Loja S.A.", "Oficina Boreal", "OFICINA BOREAL LTDA")
	for message, expected := range map[string]string{
		"Notas da padaria aurora, por favor": "Padaria Aurora Ltda",
		"Notas da PADARIA AURORA CENTRO":     "Padaria Aurora Centro ME",
		"Nota da loja":                       "",
		"A oficina boreal pediu":             "",
		"padariaaurora sem espaço":           "",
	} {
		found := byName(registered, message)
		if expected == "" && len(found) > 0 || expected != "" && (len(found) != 1 || found[0].Name != expected) {
			t.Errorf("%q: %v", message, found)
		}
	}
}

func TestOwnCompaniesAreFoundByFirstWord(t *testing.T) {
	own := named("Aurora Comércio", "Boreal Um", "Boreal Dois", "Sol Ltda")
	if found := byLabel(own, "nota da aurora, da boreal e do sol"); len(found) != 1 || found[0].ID != "Aurora Comércio" {
		t.Error(found)
	}
}

func TestCoreDropsLegalWords(t *testing.T) {
	for name, expected := range map[string]string{"Aurora S/A": " aurora ", "Aurora Comércio Ltda. ME": " aurora comercio ", "ME": " me "} {
		if found := core(name); found != expected {
			t.Errorf("%q: %q", name, found)
		}
	}
}
