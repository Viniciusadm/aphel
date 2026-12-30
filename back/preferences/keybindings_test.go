package preferences

import "testing"

func TestTidyChord(t *testing.T) {
	for written, tidied := range map[string]string{
		" Shift+Mod+K ": "mod+shift+k", "G H": "g h", "F24": "f24", "é": "é", "ctrl+plus": "ctrl+plus", "?": "?",
		"f25": "", "f0": "", "f05": "", "f": "f", "mod+mod+a": "", "mod+": "", "a+b": "", "a b c": "", "a  b": "", "": "", "+": "",
	} {
		chord, valid := tidyChord(written)
		if chord != tidied || valid != (tidied != "") {
			t.Errorf("%q became %q, %v", written, chord, valid)
		}
	}
}
