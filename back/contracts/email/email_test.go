package email

import "testing"

func TestAddresses(t *testing.T) {
	for written, expected := range map[string]string{
		" <ANA@exemplo.com.br> ": "", "": "must not be empty", "ana": "must be a valid e-mail address", "ana@exemplo": "must be a valid e-mail address",
		"@a.b": "must be a valid e-mail address", "a@b.c;d": "must be a valid e-mail address",
	} {
		if _, problem := NormalizeAddress(written); problem != expected {
			t.Errorf("%q: %q", written, problem)
		}
	}
	if AddressHash("<Ana@Exemplo.com>") != AddressHash("ana@exemplo.com") {
		t.Error("the same address has two hashes")
	}
}
