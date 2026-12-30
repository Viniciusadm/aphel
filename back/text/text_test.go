package text

import "testing"

func TestFolding(t *testing.T) {
	if got := Fold("Ação Nº 1  "); got != "acao no 1" {
		t.Errorf("%q", got)
	}
	if got := NormalizeName(" José & Filhos, Ltda. "); got != "jose filhos ltda" {
		t.Errorf("%q", got)
	}
	if Truncate("ação", 4) != "ação" || Truncate("ações", 4) != "açõe…" || Cut("ações", 2) != "aç" {
		t.Error("cuts letters, not bytes")
	}
}
