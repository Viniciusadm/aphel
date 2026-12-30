package identify

import (
	"slices"
	"testing"
)

func TestDomains(t *testing.T) {
	for sender, expected := range map[string]string{"ana@Aurora.com.br": "aurora.com.br", "ana@gmail.com": "", "ana": "", "ana@local": ""} {
		if found := emailDomain(sender); found != expected {
			t.Errorf("%q: %q", sender, found)
		}
	}
	if domainLabel("aurora.com.br") != "aurora" || domainLabel("a.com") != "" {
		t.Error("label")
	}
}

func TestDocumentsInTheMessage(t *testing.T) {
	found := cnpjsIn("CNPJ 11.222.333/0001-81 e 11222333000181; telefone 11 99999-0000, 11.222.333/0001-82")
	if !slices.Equal(found, []string{"11222333000181"}) {
		t.Error(found)
	}
}

func TestTerms(t *testing.T) {
	if termOf(` "Aurora" `) != "Aurora" || termOf("a") != "" {
		t.Error("term")
	}
}
