package imports

import "testing"

func TestNormalizeLabel(t *testing.T) {
	for written, expected := range map[string]string{
		"  Razão_Social (matriz) ": "razao social matriz", "E-mail 2": "e mail 2", "漢字": "", "Ýsla": "ysla",
	} {
		if found := NormalizeLabel(written); found != expected {
			t.Errorf("%q became %q", written, found)
		}
	}
}
