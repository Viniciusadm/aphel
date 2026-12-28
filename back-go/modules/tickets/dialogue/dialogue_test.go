package dialogue

import (
	"slices"
	"testing"
)

func TestAnswersKeepOnlyThePerson(t *testing.T) {
	lines := []Line{{"assistant", "Qual?"}, {"user", " Fiscal "}, {"user", "  "}, {"assistant", "Certo"}, {"user", "Sim"}}
	if found := Answers(lines); !slices.Equal(found, []string{"Fiscal", "Sim"}) {
		t.Error(found)
	}
	long := make([]Line, mostLines+5)
	for index := range long {
		long[index] = Line{"user", "a"}
	}
	if found := Answers(long); len(found) != mostLines {
		t.Error(len(found))
	}
}

func TestOptionsAreTidyAndFew(t *testing.T) {
	if found := Options([]string{" a ", "", "b", "c", "d", "e"}); !slices.Equal(found, []string{"a", "b", "c", "d"}) {
		t.Error(found)
	}
	if KindOf(" proposal ") != Proposal || KindOf("other") != Question {
		t.Error("kind")
	}
}
