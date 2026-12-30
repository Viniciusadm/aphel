package sheet

import (
	"reflect"
	"testing"
)

func TestReadReturnsWhatXLSXWrote(t *testing.T) {
	content, err := XLSX([]string{"Nome", "Valor", "Nota"}, [][]Cell{{"Ana & Cia", 12.5, nil}, {nil, nil, nil}, {"Bia", float64(3), "=1+1"}})
	if err != nil {
		t.Fatal(err)
	}
	found, err := Read(content)
	expected := []Row{{1, []string{"Nome", "Valor", "Nota"}}, {2, []string{"Ana & Cia", "12.5", ""}}, {4, []string{"Bia", "3", "'=1+1"}}}
	if err != nil || !reflect.DeepEqual(found, expected) {
		t.Errorf("%v %v", found, err)
	}
}

func TestDatedFormats(t *testing.T) {
	for code, expected := range map[string]bool{"dd/mm/yyyy": true, "0.00": false, `"dias" 0`: false, "[Red]0": false, "h:mm": true, `0\d`: false} {
		if datedFormat(code) != expected {
			t.Error(code)
		}
	}
}

func TestReadRejectsOtherFiles(t *testing.T) {
	if _, err := Read([]byte("PK\x03\x04nada")); err == nil {
		t.Error("a broken package was accepted")
	}
}
