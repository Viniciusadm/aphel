package organizations

import (
	"slices"
	"testing"
)

func parent(id string) *string { return &id }

func ids(members []member) []string {
	found := make([]string, len(members))
	for index := range members {
		found[index] = members[index].id
	}
	return found
}

func TestKeepReachableDropsBranchesWithoutVisibleCompanies(t *testing.T) {
	known := &reading{visible: []string{"c"}, members: []member{{"a", nil, 0}, {"b", parent("a"), 1}, {"c", parent("b"), 2}, {"d", parent("a"), 1}}}
	known.keepReachable()
	if got := ids(known.members); !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Errorf("got %v", got)
	}
}

func TestDepthFirstOrdersSiblingsByNameAndHiddenOnesLast(t *testing.T) {
	known := &reading{members: []member{{"a", parent("outside"), 0}, {"b", parent("a"), 1}, {"c", parent("a"), 1}, {"d", parent("a"), 1}, {"e", parent("c"), 2}}}
	ordered := known.depthFirst(map[string]string{"a": "Matriz", "c": "beta", "d": "Alfa", "e": "Zeta"})
	if got := ids(ordered); !slices.Equal(got, []string{"a", "d", "c", "e", "b"}) {
		t.Errorf("got %v", got)
	}
}

func TestLimitForgetsCompaniesBeyondTheMost(t *testing.T) {
	known := &reading{}
	for index := range mostCompanies + 2 {
		id := string(rune('a'+index%26)) + string(rune(index+300))
		known.members, known.visible = append(known.members, member{id: id}), append(known.visible, id)
	}
	known.limit()
	if len(known.members) != mostCompanies || len(known.visible) != mostCompanies || !known.truncated {
		t.Errorf("kept %d members and %d visible", len(known.members), len(known.visible))
	}
}
