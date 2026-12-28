package payload

import (
	"testing"

	"aphel/fault"
)

func TestIdentifierProblems(t *testing.T) {
	for written, expected := range map[string]string{
		"x":         "invalid character: found `x` at 0",
		"12":        "invalid length: found 2",
		"1-2":       "invalid group count: expected 5, found 2",
		"1-2-3-4-5": "invalid group length in group 0: expected 8, found 1",
	} {
		if found := UUIDProblem(written); found != expected {
			t.Errorf("%q: %q", written, found)
		}
	}
}

func TestIdentifierProblemEndsAtTheText(t *testing.T) {
	var target struct {
		Owner *UUID `json:"owner"`
	}
	found := problemOf(Decode([]byte(`{"owner":"x"}`), &target))
	if found != "UUID parsing failed: invalid character: found `x` at 0 at line 1 column 12" {
		t.Fatal(found)
	}
}

type shapedChoice struct {
	Kind string `json:"kind"`
	Size *int64 `json:"size"`
}

func (s *shapedChoice) Missing(given func(string) bool) string {
	if s.Kind == "box" && !given("size") {
		return "size"
	}
	return ""
}

func TestFieldsRequiredByAnother(t *testing.T) {
	var target struct {
		Shape shapedChoice `json:"shape"`
	}
	if found := problemOf(Decode([]byte(`{"shape":{"kind":"box"}}`), &target)); found != "missing field `size` at line 1 column 24" {
		t.Error(found)
	}
	if err := Decode([]byte(`{"shape":{"kind":"line"}}`), &target); err != nil {
		t.Error(err)
	}
}

func problemOf(err error) string {
	if known := fault.From(err); len(known.Fields) > 0 {
		return known.Fields[0].Message
	}
	return ""
}
