package config

import "testing"

func TestInterpretsValues(t *testing.T) {
	t.Setenv("APHEL_NAME", "aphel")
	for written, expected := range map[string]string{
		"plain":                "plain",
		"plain # note":         "plain",
		"a#b":                  "a#b",
		"# note":               "",
		`'kept $APHEL_NAME'`:   "kept $APHEL_NAME",
		`"x ${APHEL_NAME}\n"`:  "x aphel\n",
		`"a \"b\" \$c" # note`: `a "b" $c`,
		"mysql://$APHEL_NAME@": "mysql://aphel@",
	} {
		if value, closed := interpret(written); !closed || value != expected {
			t.Errorf("%s became %q", written, value)
		}
	}
	if _, closed := interpret(`"open`); closed {
		t.Error("an unfinished quote was accepted")
	}
}
